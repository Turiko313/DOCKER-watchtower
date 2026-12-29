"""Optional UI regression checks; uses simulated Docker/Watchtower, never real containers.

Run: python dashboard/tests/browser_manual_actions.py [--browser-executable PATH]
Requires Playwright and its Chromium browser, separately from runtime dependencies.
"""
import argparse
import copy
import tempfile
import threading
import time
from pathlib import Path
from unittest.mock import Mock, patch

from playwright.sync_api import expect, sync_playwright
from werkzeug.serving import make_server

from test_manual_updates import container, dashboard_app


def run(browser_executable=None):
    group_image = "jrottenberg/ffmpeg:8.1.4-ubuntu2404@sha256:" + "abcdef01" * 8
    solo_image = "jrottenberg/ffmpeg:8.1-nvidia@sha256:" + "01234567" * 8
    inventory = [container("app.one", group_image), container("app-two", group_image),
                 container("excluded", group_image, enabled=False),
                 container("solo", solo_image)]
    states = {c["name"]: dict(name=c["name"], id="id-" + c["name"],
                             started_at="before", status="running") for c in inventory}
    update_calls, restart_calls = [], []
    mode = {"update_failure": False, "selection_unavailable": False}
    selection = {
        c["name"]: dict(enabled=True, monitor_only=c["name"] == "app-two", no_pull=False)
        for c in inventory if c["watchtower_enabled"]}

    def update(*_args, **kwargs):
        update_calls.append(kwargs["params"])
        time.sleep(.15)
        response = Mock(status_code=200)
        scanned = len(kwargs["params"]["container"].split(","))
        response.json.return_value = {"summary": dict(scanned=scanned, updated=0,
                                                      failed=int(mode["update_failure"]), skipped=0)}
        return response

    def restart(names):
        restart_calls.append(names)
        time.sleep(.15)
        for name in names:
            states[name]["started_at"] += "-restarted"
        return [dict(name=name, status="success") for name in names]

    patches = [patch.object(dashboard_app, "list_containers", return_value=inventory),
               patch.object(dashboard_app, "get_watched_containers", side_effect=lambda:
                   None if mode["selection_unavailable"] else selection),
               patch.object(dashboard_app, "get_watchtower_metrics", return_value={}),
               patch.object(dashboard_app, "get_update_statuses", return_value={}),
               patch.object(dashboard_app.http_requests, "post", side_effect=update),
               patch.object(dashboard_app, "restart_containers", side_effect=restart),
               patch.object(dashboard_app, "container_states", side_effect=lambda names: [
                   copy.deepcopy(states[name]) for name in names])]
    for active_patch in patches:
        active_patch.start()
    server = make_server("127.0.0.1", 0, dashboard_app.app, threaded=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            options = dict(headless=True)
            if browser_executable:
                options["executable_path"] = browser_executable
            browser = playwright.chromium.launch(**options)
            page = browser.new_page(http_credentials=dict(username="test-user", password="test-password"),
                                    viewport=dict(width=1540, height=1100))
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.goto(f"http://127.0.0.1:{server.server_port}")
            page.wait_for_load_state("networkidle")

            def button(action, target):
                return page.locator(f'form[data-action="{action}"]').filter(
                    has=page.locator(f'input[value="{target}"]')).locator("button")

            def settled():
                page.wait_for_function("() => !window.actionInProgress")
                page.wait_for_load_state("networkidle")
                # Color checks below assert the resting state, not :hover.
                page.mouse.move(0, 0)

            def check_layout(width):
                page.set_viewport_size(dict(width=width, height=1100))
                assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth"), width
                assert page.locator(".table-scroll").evaluate("el => el.scrollWidth <= el.clientWidth"), width
                for cell in page.locator("tbody tr:visible td:nth-child(3)").all():
                    assert cell.inner_text() in (group_image, solo_image)
                    assert cell.evaluate("el => el.scrollWidth <= el.clientWidth"), width
                    if width == 1540:
                        assert cell.evaluate("""el => {
                            const range = document.createRange();
                            range.selectNodeContents(el);
                            return range.getClientRects().length > 1;
                        }""")

            check_layout(1540)
            group_update = button("update", group_image)
            group_restart = button("restart", group_image)
            expect(page.locator(".btn-update")).to_have_count(5)
            expect(page.locator(".btn-restart")).to_have_count(5)
            expect(group_update).to_have_css("background-color", "rgb(31, 111, 235)")
            expect(group_restart).to_have_css("background-color", "rgb(31, 111, 235)")
            expect(button("update", "excluded")).to_be_enabled()
            expect(button("restart", "excluded")).to_be_enabled()

            page.locator(".group-header strong").click()
            for width in (320, 390, 850, 851, 1024, 1540):
                check_layout(width)
            expect(page.locator('.group-header td').nth(4)).to_contain_text("2/3 surveillés")
            expect(page.locator('.group-child').filter(has_text="app.one").locator('td').nth(4)).to_have_text("automatique")
            expect(page.locator('.group-child').filter(has_text="app-two").locator('td').nth(4)).to_have_text("surveillance seule")
            expect(page.locator('.group-child').filter(has_text="excluded").locator('td').nth(4)).to_have_text("non")
            button("update", "excluded").click()
            settled()
            assert update_calls == [{"container": "^excluded$"}], update_calls
            update_calls.clear()
            page.locator(".group-header strong").click()
            group_update.click()
            expect(group_restart).to_have_attribute("aria-disabled", "true")
            expect(group_update).to_have_css("opacity", "1")
            expect(group_restart).to_have_css("opacity", "1")
            settled()
            assert update_calls == [{"container": r"^app\.one$,^app\-two$,^excluded$"}], update_calls
            expect(page.locator(".group-header")).to_have_attribute("data-open", "0")
            expect(group_update).to_have_attribute("data-result", "success")
            expect(group_update).to_have_css("background-color", "rgb(35, 134, 54)")
            expect(group_restart).not_to_have_attribute("data-result", "success")
            page.evaluate("() => window.refreshDashboard()")
            settled()
            expect(group_update).to_have_attribute("data-result", "success")
            page.reload()
            page.wait_for_load_state("networkidle")
            expect(group_update).to_have_attribute("data-result", "success")

            # Advancing the browser clock avoids a two-minute test delay and
            # verifies the real expiration logic across periodic table refreshes.
            page.clock.install()
            page.clock.fast_forward(119000)
            expect(group_update).to_have_attribute("data-result", "success")
            page.clock.fast_forward(2000)
            expect(group_update).not_to_have_attribute("data-result", "success")
            expect(group_update).to_have_css("background-color", "rgb(31, 111, 235)")

            page.locator(".group-header strong").click()
            mode["update_failure"] = True
            button("update", "app.one").click()
            settled()
            expect(button("update", "app.one")).to_have_attribute("data-result", "error")
            expect(button("update", "app.one")).to_have_css("background-color", "rgb(182, 35, 36)")
            page.clock.fast_forward(121000)
            expect(button("update", "app.one")).to_have_attribute("data-result", "error")
            mode["update_failure"] = False
            button("update", "app.one").click()
            settled()
            expect(button("update", "app.one")).to_have_attribute("data-result", "success")

            button("restart", "excluded").click()
            settled()
            assert restart_calls[-1] == ["excluded"], restart_calls
            expect(button("restart", "excluded")).to_have_attribute("data-result", "success")
            expect(button("update", "excluded")).to_be_enabled()
            group_restart.click()
            settled()
            assert restart_calls[-1] == ["app.one", "app-two", "excluded"], restart_calls
            expect(group_restart).to_have_attribute("data-result", "success")

            # Emulate a dashboard restart: the POST connection closes but Docker
            # reports a new StartedAt when the status endpoint becomes reachable.
            interrupted_posts = []

            def interrupt_restart(route):
                interrupted_posts.append(route.request.post_data)
                states["solo"]["started_at"] += "-reconnected"
                route.abort("connectionreset")

            page.route("**/restart", interrupt_restart)
            button("restart", "solo").click()
            expect(button("restart", "solo")).to_have_attribute("aria-busy", "true")
            page.clock.fast_forward(3000)
            settled()
            expect(button("restart", "solo")).to_have_attribute("data-result", "success")
            assert len(interrupted_posts) == 1, "Restart mutation was retried"
            page.unroute("**/restart", interrupt_restart)

            # A non-success HTTP code must never paint green even with a
            # misleading success property in the response body.
            page.route("**/update", lambda route: route.fulfill(
                status=500, json=dict(status="success", message="Invalid success")))
            button("update", "solo").click()
            settled()
            expect(button("update", "solo")).to_have_attribute("data-result", "error")
            page.unroute("**/update")

            # Runtime selection and outages must survive partial refreshes.
            mode["selection_unavailable"] = True
            page.evaluate("() => window.refreshDashboard()")
            settled()
            expect(page.locator('.group-header td').nth(4)).to_have_text("indisponible")
            expect(page.locator('.metric-card').filter(has_text="Surveillés").locator('.value')).to_have_text("?")
            mode["selection_unavailable"] = False
            selection["excluded"] = dict(enabled=True, monitor_only=False, no_pull=False)
            page.evaluate("() => window.refreshDashboard()")
            settled()
            expect(page.locator('.group-header td').nth(4)).to_contain_text("3/3 surveillés")

            screenshot = Path(tempfile.gettempdir()) / "watchtower-container-actions.png"
            page.screenshot(path=str(screenshot), full_page=True)
            check_layout(390)
            # A user can still access both first-column actions on a small screen.
            expect(group_update).to_be_visible()
            expect(group_restart).to_be_visible()
            assert not errors, errors
            print("Browser checks passed: scoped actions, colors, 120-second expiry, persistent errors, "
                  "refresh/reload, retry, reconnect without duplicate restart, HTTP errors, "
                  "Watchtower modes/groups/outages/recovery, mobile.")
            print(f"Screenshot: {screenshot}")
            browser.close()
    finally:
        server.shutdown()
        for active_patch in reversed(patches):
            active_patch.stop()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser-executable")
    run(parser.parse_args().browser_executable)
