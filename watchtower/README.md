# Extension des actions manuelles

`manual-update.patch` s'applique uniquement au commit Watchtower vérifié par le
Dockerfile. `overlay/` ajoute les fichiers Go de l'endpoint `/v1/manual-update`
et ses tests. La construction vérifie le patch et exécute les tests des packages
routes, container, container/client et settings/config/update avant de compiler le binaire.

L'endpoint manuel réutilise le pipeline de remplacement Docker, les notifications
et le verrou partagé du moteur. Une cible conteneur est obligatoire et le dashboard
transmet des noms échappés et ancrés. La politique de sélection est propre à la
requête : aucun label, filtre global ni réglage du client partagé n'est modifié.
Les requêtes normales `/v1/update` et les passages planifiés conservent leurs règles.

Les conteneurs arrêtés sont inclus et ne sont pas réactivés. Les labels de
surveillance seule, de non-téléchargement et de délai d'attente d'image n'empêchent
pas une action manuelle; un `WATCHTOWER_NO_PULL=true` explicitement configuré au
niveau du processus reste une politique de mise à jour depuis le cache local.

## Récupération après échec de la restauration

Le correctif `compose-recovery.patch` ajoute une vérification après un
double échec de démarrage et de restauration avec des identifiants introuvables.
Le moteur vérifie à nouveau que les deux identifiants ont disparu. Le service
initial doit avoir été en marche, sans pause, avec redémarrage autorisé.

Le candidat doit avoir moins de deux minutes, être à l’état `created` sans
erreur Docker, porter le même nom et avoir la même référence d’image, le même
périmètre Watchtower, les mêmes labels Compose de projet, service, numéro et
empreinte de configuration, ainsi que la même politique de redémarrage
(`always` ou `unless-stopped`). Le moteur vérifie à nouveau le candidat par
identifiant avant de tenter un démarrage unique. Le rapport conserve l’échec
initial même si le démarrage réussit.

Cette récupération ne synchronise pas les outils externes. Éviter les
recréations Compose et les nettoyages Docker pendant les mises à jour.
Les tests du paquet Go `internal/update/restart` font partie de la construction.
