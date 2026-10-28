# PAM Desktop Manager

Gestionnaire de connexions RDP / SSH adossé à la **passerelle d'accès PAM** :

- authentification sur la plateforme PAM (mot de passe, push mobile,
  OTP/OATH, SMS, e-mail, appel, IdP fédéré SAML/OIDC) avec une interface graphique ;
- récupération automatique des machines accessibles (portail d'accès PAM : comptes
  vaultés et cibles ZSP) ;
- un double-clic ouvre la session :
  - **RDP** : la session s'affiche **dans un onglet de l'application** (libfreerdp
    intégrée). L'onglet peut être **détaché** dans une fenêtre séparée, puis rattaché, sans
    reconnexion. L'authentification utilise le **mot de passe MFA caching** (`DPA-RDP`)
    ou le fichier `.rdp` généré par la plateforme. Le client FreeRDP externe reste disponible ;
  - **SSH** : un onglet terminal intégré (xterm.js) se connecte à la passerelle PAM avec la
    **clé SSH MFA caching**. Il utilise le client OpenSSH du système dans un pseudo-terminal
    (ou, au choix, le moteur natif Go). Un terminal externe est aussi possible ;
  - **SFTP** (cibles SSH) : un onglet de transfert de fichiers à deux volets, l'ordinateur
    local à gauche et le serveur à droite, à la manière de FileZilla ;
- RDP : **dossier d'échange** alimenté par glisser-déposer et **dossiers partagés**
  (redirection de lecteurs, `\\tsclient\<nom>` dans la session) ;
- entrées locales (cibles connues mais absentes du portail), dossiers, favoris, récents,
  recherche, thème sombre/clair.

Fonctionne sur macOS, Windows et Linux (Wails v2 + React).

## Architecture

```
main.go / app.go            Liaison Wails : API exposée à l'interface
internal/pam/identity       Dialogue MFA (Start/AdvanceAuthentication) piloté par l'UI
internal/pam/client         Services du SDK : assets du portail, SSO (mot de passe,
                            clé SSH, fichier RDP) – refresh du jeton géré par le SDK
internal/launch             Arguments FreeRDP, client FreeRDP externe, terminal externe
internal/rdpembed           RDP intégré : libfreerdp (cgo, tag « freerdp »), flux WebSocket local
frontend/src/rdp            Affichage <canvas>, clavier/souris, onglet et fenêtre détachée
internal/sshterm            Sessions SSH et SFTP intégrées (OpenSSH ou x/crypto/ssh, TOFU sur la passerelle)
internal/files              Listes, renommage, suppression et copies récursives local ⇄ SFTP
frontend/src/sftp           Onglet de transfert de fichiers (deux volets, file de transferts)
internal/store              Paramètres et entrées locales (JSON dans le dossier de config)
frontend/                   React + TypeScript + xterm.js
```

Le SDK (`github.com/cyberark/idsec-sdk-golang`) gère le MFA
interactif via des invites terminal, inutilisables dans une GUI. `internal/pam/identity.go`
rejoue donc le même dialogue d'authentification sous forme de machine à états. Le jeton plateforme
obtenu est ensuite injecté dans `auth.IdsecISPAuth`, puis tous les appels passent par le SDK :
`access/assets`, `sia/sso` et le refresh du jeton.

### RDP intégré

```
libfreerdp (thread de session) ──images RGBA──▶ Session (copie de l'écran) ──WebSocket 127.0.0.1──▶ <canvas> (onglet)
          ▲                                                    │                       └─▶ <canvas> (fenêtre détachée)
          └──── clavier / souris / redimensionnement ◀─────────┘
```

- `shim.c` pilote le client FreeRDP 3. Il reprend l'analyseur de ligne de commande de FreeRDP,
  donc les mêmes options que le client externe (passerelle PAM, `/cert`, résolution
  dynamique…). Il remonte les rectangles modifiés, les curseurs, les messages de la
  passerelle et les erreurs.
- Le flux est servi sur `127.0.0.1`, protégé par un jeton aléatoire par session.
- Une fenêtre détachée est un second processus de l'application, ouvert sur le même flux.
  Le jeton lui est transmis par variable d'environnement, jamais dans la ligne de commande.
- La session reste dans le processus principal : détacher ou rattacher ne reconnecte pas.
- Clavier (Paramètres → RDP → Clavier, et bouton « Clavier » de la barre de session pour
  changer de mode sans se reconnecter) :
  - **touches physiques** (défaut) : les scancodes sont envoyés, la disposition de la session
    Windows s'applique. Il faut la même disposition des deux côtés ;
  - **caractères** : chaque caractère tapé avec la disposition du poste local est converti en
    touches de la disposition du serveur (`frontend/src/rdp/layouts.ts` : FR, BE, CH-FR,
    CH-DE, DE, US, UK, ES, IT), touches mortes du serveur comprises pour les lettres
    accentuées absentes de son clavier (ê = ^ puis e). La disposition du serveur se choisit
    par session dans la barre d'outils. Les événements Unicode RDP ne servent qu'aux caractères
    introuvables : la passerelle PAM annonce les accepter mais ne les transmet pas (vérifié
    avec la trace). Les raccourcis (Ctrl+C, Alt+Tab, Win…), flèches et touches de fonction
    restent des scancodes ; les modificateurs ne sont transmis qu'avec un raccourci ou seuls
    (touche Windows). Les touches mortes locales et Option (macOS) / AltGr composent localement.
    « Taper le presse-papiers » utilise la même conversion ;
  - **disposition annoncée** (`/kbd:layout`) : celle du poste local par défaut (source de
    saisie macOS, disposition Windows, `setxkbmap` sous Linux), ou une disposition choisie.
    Windows l'applique à l'ouverture de la session si elle est installée sur le serveur. Elle
    vaut aussi pour le client externe, qui ne propose pas le mode Unicode ;
  - le bouton « Taper le presse-papiers » saisit un texte dans la session.
- Profil de session (moteur intégré **et** client `sdl-freerdp` externe, qui reçoivent les
  mêmes arguments) :
  - pipeline graphique, RemoteFX progressif, **sans H.264** (option dans les paramètres) ;
  - effets visuels du profil « détection automatique » (glissement plein contenu, animations,
    composition), et un « profil allégé » en option pour les liaisons lentes ;
  - lissage des polices, compression RDP 6.1 (défaut FreeRDP) ;
  - TLS seul vers le proxy PAM (pas de NLA), TLS 1.2.
- Réactivité à travers la passerelle PAM (mesurée : 67 ms entre le geste et l'affichage du
  survol Windows, contre plus d'une seconde auparavant) :
  - **correctif FreeRDP** (`scripts/patches/freerdp-rdg-nonblocking-read.patch`, appliqué par
    `build-freerdp.sh`). Via une RD Gateway, FreeRDP 3.32 attend le paquet suivant du serveur
    quand la boucle de session interroge le réseau sans données, ce qui gèle la session 1 à 2 s
    au repos. Le correctif rend la main immédiatement. Le client `sdl-freerdp` 3.32 de
    Homebrew présente le même défaut ;
  - les saisies (souris, clavier, texte, redimensionnement) sont mises en file et envoyées par
    le thread de session lui-même, réveillé immédiatement. Écrire depuis un
    autre thread bloque derrière la lecture réseau de la passerelle ;
  - trace de diagnostic : voir « Diagnostic » ci-dessous (`rdp-trace.log`).
- Netteté sur écran HiDPI : la session intégrée est ouverte à la résolution
  physique de l'onglet (par exemple 2880×1720 au lieu de 1440×860) avec une mise à l'échelle
  Windows de 200 % (`/scale-desktop`, `/scale-device`, et la même échelle lors des
  redimensionnements). Chaque pixel distant est affiché sur un pixel de l'écran, aligné sur la
  grille. Le transport local (WebSocket, pixels bruts sans perte) n'altère pas l'image.
  Réglage « Résolution de la session intégrée » :
  - **Automatique** (défaut) : HiDPI, sauf si le serveur n'ouvre pas le pipeline graphique
    (accélération graphique désactivée côté serveur). Windows envoie alors des bitmaps encodés
    en logiciel, dont le coût suit le nombre de pixels : mesuré, le serveur ne produisait que
    3 à 4 images par seconde d'une fenêtre déplacée en HiDPI. La session passe d'elle-même en
    résolution logique (4 fois moins de pixels) via le canal d'affichage, sans reconnexion,
    et les connexions suivantes vers la même cible démarrent directement ainsi ;
  - **HiDPI** : toujours en pixels physiques ;
  - **Logique** : toujours en points (image agrandie, moins nette, moins de pixels).
- Rendu :
  - FreeRDP dessine directement dans un tampon partagé avec Go ;
  - le rappel de fin d'image ne fait que transmettre la liste précise des rectangles modifiés
    (environ 15 µs, contre 2 ms pour l'ancienne copie) : l'accusé de réception d'image repart
    aussitôt vers le serveur, qui règle son débit dessus ;
  - le thread de session tourne en priorité interactive sur macOS ;
  - toutes les tuiles d'une image partent dans un seul message, dessiné d'un bloc au prochain
    rafraîchissement de l'écran : une image n'apparaît jamais à moitié peinte ;
  - au plus un message par rafraîchissement (15 ms), après 2 ms de regroupement. Sans pipeline
    graphique (accélération graphique désactivée côté serveur), Windows envoie chaque bitmap
    64×64 comme une mise à jour séparée, jusqu'à 2 400 par seconde quand une fenêtre bouge :
    transmises une à une, elles dessinaient la fenêtre par morceaux ;
  - une image peut être en vol pendant que la précédente est dessinée (fenêtre de contrôle de
    flux = 1,5 × la dernière image) : une image HiDPI complète fait environ 20 Mo ;
  - caches bitmap et hors écran activés (`/cache:bitmap:on,offscreen:on`), comme mstsc et RDM,
    pour ce même chemin bitmap ;
  - banc d'essai : `PAM_RDP_BENCH=2880x1720` (onglet HiDPI) ou `PAM_RDP_BENCH=2880x1720,tiles`
    (mises à jour 64×64 étalées, comme sans pipeline graphique).
- Banc d'essai de l'affichage : `PAM_RDP_BENCH=1 "…/PAM Desktop Manager.app/Contents/MacOS/pam-desktop-manager"`
  ouvre une session synthétique et affiche dans la console le débit et la latence du rendu.
  Mesure dans WKWebView : 60 images/s, latence ≈ 14 ms jusqu'à l'affichage (synchronisé sur
  le rafraîchissement de l'écran).
- Performances :
  - FreeRDP décode en BGRA, le format de ses chemins SIMD/NEON ;
  - H.264 (GFX AVC420/AVC444, optionnel) est décodé par OpenH264, compilé en statique ;
  - l'écran est découpé en tuiles de 64×64 : seules les tuiles modifiées sont envoyées, et
    une tuile d'une seule couleur part sous forme de simple remplissage ;
  - le spectateur accuse réception de ce qu'il a dessiné et le moteur garde au plus 4 Mo en
    vol : en cas de charge, les images intermédiaires sont sautées au lieu de s'accumuler.
- Fichiers (moteur intégré et client externe) :
  - **dossier d'échange** (`~/PAM Transferts` par défaut), redirigé dans chaque session sous
    `\\tsclient\Transferts`. Les fichiers et dossiers glissés depuis le Finder ou
    l'Explorateur sur une session y sont copiés (sans écraser : « nom (2) »). Dans l'autre sens,
    ce qui est déposé dans `\\tsclient\Transferts` côté Windows arrive dans ce dossier. Le
    bouton « Dossier d'échange » de la barre de session l'ouvre ;
  - **dossiers partagés** (paramètres RDP → Lecteurs et fichiers) : chaque dossier est
    redirigé (`/drive:<nom>,<chemin>`) et apparaît dans l'Explorateur de la session ;
  - la stratégie du serveur doit autoriser la redirection de lecteurs ;
  - FreeRDP ne permet pas de déposer un fichier à un endroit précis du bureau distant. Cela
    passerait par le transfert de fichiers du presse-papiers, non pris en charge par libfreerdp
    sur macOS. Le dossier d'échange le remplace.
- Pas encore pris en charge en mode intégré : presse-papiers partagé, son. Utilisez le client
  externe si besoin.

### SFTP

- Ouverture : clic droit sur une cible SSH → « Transfert de fichiers (SFTP) », bouton « SFTP »
  du ruban ou bouton du tableau de bord.
- Même moteur et même clé MFA caching que le terminal : avec OpenSSH, le client du système lance
  le sous-système `sftp` (`ssh -s … sftp`) et le protocole passe par ses entrées / sorties
  (`github.com/pkg/sftp`). Le moteur natif Go se connecte directement.
- Volets : chemin éditable, parent, dossier de départ, actualiser, nouveau dossier, tri par nom,
  taille ou date, sélection multiple (⌘/Ctrl, Maj).
- Transferts :
  - glisser des éléments d'un volet à l'autre, ou sur un dossier précis ;
  - double-clic sur un fichier ;
  - fichiers déposés depuis le Finder ou l'Explorateur sur le volet distant ;
  - les dossiers sont copiés récursivement et les dates de modification conservées ;
  - avant d'écraser des éléments existants, l'application demande confirmation.
- File de transferts : progression, annulation, requêtes SFTP concurrentes pour le débit.
- Clic droit : ouvrir, envoyer / télécharger, ouvrir avec l'application par défaut (local),
  renommer (F2), supprimer (⌦ ou ⌘⌫, avec confirmation), nouveau dossier, actualiser (F5),
  copier le chemin. ⌫ remonte au dossier parent.

### Bases de données PostgreSQL

Les cibles PostgreSQL du portail (et les entrées locales de type PostgreSQL) s'ouvrent dans un
onglet « base de données », à la manière des outils Database d'IntelliJ IDEA.

- Connexion par le proxy de base de données PAM : hôte `<sous-domaine>.postgres.<domaine>`,
  port 5432, utilisateur `<identifiant>#<sous-domaine>@[<compte cible>@]<adresse>[#<réseau>]`
  (format du SDK), mot de passe = jeton MFA caching de base de données (`DPA-DB`). TLS vérifié
  avec les autorités du système (option « sans vérification » dans les paramètres).
- Moteur : `internal/pg` (pgx). Une réserve de connexions par base pour l'explorateur et les
  éditeurs de données ; une connexion dédiée par console SQL (état de session, transactions).
  Les valeurs circulent en texte, comme psql les affiche.
- Explorateur arborescent : bases → schémas → tables, vues, vues matérialisées, séquences,
  fonctions, types → colonnes, clés, index, clés étrangères, déclencheurs ; rôles. Menus
  contextuels d'administration (créer, renommer, supprimer, propriétaire, commentaire, colonnes,
  index, rôles…) : le SQL généré est affiché avant exécution, avec la possibilité de l'ouvrir
  dans une console. DDL de chaque objet.
- Consoles SQL : éditeur CodeMirror avec coloration et complétion selon le schéma, exécution
  de l'instruction courante, de la sélection ou du script, EXPLAIN, annulation, résultats en
  grille, sortie (notices, durées), auto-commit ou transactions manuelles (Commit / Rollback).
- Éditeur de données : filtre WHERE, tri, pagination, édition des cellules, ajout, duplication
  et suppression de lignes, aperçu puis validation des modifications en une transaction
  (lignes identifiées par la clé primaire, ou `ctid` sans clé).
- Client CLI : `psql` dans un onglet terminal (menu contextuel « Console psql » ou bouton de
  l'onglet), le jeton passant par `PGPASSWORD`. psql 16 ou plus récent pour le TLS vérifié
  (`PGSSLROOTCERT=system`).
- Développement sans proxy PAM : `go run ./tools/devpg` lance un PostgreSQL local avec des
  données d'exemple, puis `PAM_DB_DEV="host=127.0.0.1 port=55432 user=postgres
  password=postgres dbname=shop"` ouvre directement un onglet base de données sur ce serveur
  (sans connexion PAM). `PAM_DB_DEV_AUTOPILOT=1` y ajoute un parcours automatique (arbre,
  données, console, rôle, DDL) dont les étapes s'affichent sur la sortie standard.

## Prérequis

| Outil | Version |
|---|---|
| Go | ≥ 1.25 |
| Node.js | ≥ 20 |
| Wails CLI | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` |
| Linux | `libgtk-3-dev libwebkit2gtk-4.1-dev` (build avec `-tags webkit2_41`) |

### FreeRDP intégré (recommandé)

Le moteur intégré est activé par l'option de compilation `-tags freerdp`. La bibliothèque
est compilée **en statique** (FreeRDP et OpenSSL) et liée dans l'exécutable : aucune
installation de FreeRDP n'est nécessaire sur le poste.

```bash
scripts/build-freerdp.sh          # libfreerdp minimale et statique dans third_party/freerdp (~5 min)
PKG_CONFIG=$PWD/scripts/pkg-config-static wails build -tags freerdp
```

`scripts/build-freerdp.sh` cible macOS 12 par défaut (`MACOSX_DEPLOYMENT_TARGET`). OpenSSL
vient de Homebrew : la version minimale de macOS du binaire est donc celle de la machine de
compilation. Pour viser plus ancien, compilez OpenSSL avec la même cible.

Sans `-tags freerdp`, l'application se compile sans cgo, par exemple pour Windows depuis
macOS, et utilise le client FreeRDP externe.

Windows se compile **depuis Linux** avec mingw-w64 (Debian : `apt install cmake ninja-build
nasm perl mingw-w64`) : `TARGET=windows-amd64 scripts/build-freerdp.sh` compile OpenSSL,
OpenH264 et libfreerdp (avec les mêmes correctifs) dans `third_party/freerdp-windows-amd64`,
puis `scripts/build.sh -platform windows/amd64` produit un exécutable unique, lié
statiquement, sans DLL à livrer. Les bindings JavaScript ne pouvant pas être générés par un
binaire Windows, ce build réutilise ceux de `frontend/wailsjs` (régénérés par les builds
macOS / Linux : à commiter).

### Client FreeRDP externe (optionnel)

L'application cherche, dans l'ordre : le chemin configuré dans les paramètres, puis un client
**à côté de l'exécutable** (`./freerdp/…`, ou `Contents/Resources/freerdp/` dans le bundle
macOS), puis les emplacements standards et le `PATH`. Sont reconnus `sdl-freerdp3`,
`sdl-freerdp`, `xfreerdp3`, `xfreerdp`, ainsi que `wfreerdp.exe` sous Windows.

- macOS : `brew install freerdp` (fournit `sdl-freerdp`, sans XQuartz)
- Linux : `apt install freerdp3-sdl` (ou `freerdp2-x11`)
- Windows : déposer `sdl-freerdp3.exe` (ou `wfreerdp.exe`) et ses DLL dans un dossier
  `freerdp\` à côté de `pam-desktop-manager.exe`

## Compiler

La version affichée par l'application (barre d'état, « À propos ») est celle du commit :
`git describe --tags --always --dirty`, injectée par `scripts/build.sh` et la CI. Sur un commit
tagué elle vaut `v1.0.5`, deux commits plus loin `v1.0.5-2-g1bd5186`, et se termine par `-dirty`
s'il reste des modifications non commitées. Les métadonnées du bundle macOS (`Info.plist`) et de
l'exécutable Windows reçoivent la partie numérique du dernier tag (`1.0.5`, `0.0.0` sans tag) :
le script la place dans `wails.json` le temps du build. Pour publier une version :
`git tag v1.0.6`.

```bash
scripts/build.sh                               # build avec la version du commit (RDP intégré)
export PKG_CONFIG=$PWD/scripts/pkg-config-static   # moteur RDP intégré (après build-freerdp.sh)
wails dev -tags freerdp                        # développement (rechargement à chaud)
wails build -tags freerdp                      # plateforme courante, RDP intégré
scripts/build.sh -platform windows/amd64       # Windows depuis Linux (mingw-w64, RDP intégré)
wails build -platform windows/amd64            # Windows depuis macOS (sans RDP intégré)
wails build -tags "freerdp webkit2_41"         # sur une machine Linux
go test ./internal/...                         # tests unitaires
go test -tags freerdp ./internal/rdpembed/     # RDP intégré, contre sfreerdp-server
```

### Intégration continue et releases (GitLab)

`.gitlab-ci.yml` utilise les runners SaaS Linux de GitLab.com, plus un runner macOS
auto-hébergé :

| Événement | Jobs |
|---|---|
| Push, merge request | `test` : vérification des traductions, types TypeScript, `go vet`, tests Go (Linux) |
| Tag `v*` (`git tag v1.0.6 && git push origin v1.0.6`) | builds Linux, macOS, Windows, puis release |
| Autres branches | builds Linux / macOS / Windows lancés à la main |

- **Linux** (`golang:1.26-trixie`) : libfreerdp statique, build `freerdp webkit2_41`, archive
  `.tar.gz` (nécessite GTK 3 et WebKitGTK 4.1 sur le poste).
- **Windows** (`golang:1.26-trixie`, compilation croisée mingw-w64) : libfreerdp et OpenSSL
  statiques pour Windows, exécutable unique dans un `.zip`.
- **macOS** (runner auto-hébergé, tag `macos`) : bundle `.app` compressé avec `ditto`. Le
  bundle n'est ni signé ni notarisé : Gatekeeper demande une confirmation au premier
  lancement. Tant que le Mac est éteint, le job attend et la release avec lui.
- **Release** : les archives sont déposées dans le registre de paquets génériques du projet
  (`pam-desktop-manager/<tag>`), puis la release GitLab est créée avec les liens. Le message
  d'un tag annoté (`git tag -a v1.0.6 -m "…"`) sert de notes de version.
- libfreerdp (≈ 5 min) est mise en cache par plateforme et reconstruite quand
  `scripts/build-freerdp.sh` ou les correctifs changent.

Le workflow GitHub `.github/workflows/build.yml` reste disponible (même compilation croisée
pour Windows).

#### Runner macOS

Une application macOS ne se compile qu'avec le SDK d'Apple, sur un Mac : le job `build:macos`
tourne sur un runner GitLab installé sur un Mac, avec l'exécuteur *shell* (Docker sur Mac
n'exécute que des conteneurs Linux). Prérequis : outils en ligne de commande Xcode
(`xcode-select --install`) et Homebrew ; le job installe go, node, cmake, ninja, openssl@3
et pkgconf au premier passage.

```bash
brew install gitlab-runner
gitlab-runner register --url https://gitlab.com --token <jeton glrt-…> --executor shell
brew services start gitlab-runner
```

Le jeton se crée dans *Settings → CI/CD → Runners → New project runner* avec le tag `macos`,
sans cocher « Run untagged jobs ». Le projet étant public, le runner exécute le code des
pipelines sur ce Mac :

- cocher **Protected** sur le runner : seuls les pipelines des branches et tags protégés
  l'utilisent ;
- protéger les tags `v*` (*Settings → Repository → Protected tags*) ;
- les merge requests venant de forks tournent dans le projet du fork et n'ont pas accès à ce
  runner.

## Langues

L'interface et les messages sont disponibles en **français**, **anglais**, **allemand**,
**espagnol** et **italien**. La langue suit celle du système (macOS : préférences de langue,
Windows : paramètres régionaux, Linux : `LANGUAGE` / `LANG`), à défaut l'anglais. Elle peut
être imposée dans Paramètres → Général → Langue.

Le français est la langue source : les textes sont écrits en français dans le code, dans
`t('…')` (interface, `frontend/src/i18n`) et `i18n.T / Tf / Errorf / Error("…")` (Go,
`internal/i18n`), et servent de clés aux catalogues JSON.

```bash
scripts/i18n.py extract   # ajoute les nouveaux textes aux catalogues, retire les obsolètes
scripts/i18n.py check     # échoue s'il manque une traduction (job test de la CI)
scripts/i18n.py lint      # textes français oubliés hors de t() / i18n
```

Pour ajouter une langue : son code dans `Supported` (`internal/i18n/i18n.go`), `LANGS`
(`scripts/i18n.py`) et `LANGUAGES` (`frontend/src/i18n/index.ts`), puis `extract` et traduire.

## Utilisation

1. Saisir son identifiant `prenom.nom@domaine.12345` (le tenant est découvert
   automatiquement ; sinon, renseigner le sous-domaine dans « Options avancées »).
2. Valider le MFA demandé.
3. Les machines du portail PAM apparaissent dans l'arbre, groupées par domaine,
   plateforme, méthode d'accès ou réseau. Double-clic (ou Entrée) pour se connecter.
4. Le bouton **MFA caching** affiche ou copie le mot de passe MFA caching. Il permet aussi
   d'exporter la clé SSH, pour l'utiliser avec d'autres outils.

Raccourcis : `⌘/Ctrl+F` recherche, `F5` actualiser, `⌘/Ctrl+N` nouvelle entrée,
`⌘/Ctrl+Shift+W` fermer l'onglet SSH courant.

Les onglets se réorganisent par glisser-déposer dans la barre d'onglets. Une session RDP
détachée passe en plein écran avec le bouton « Plein écran » ou `Ctrl+Alt+Entrée`. La barre
d'outils apparaît alors en approchant le pointeur du bord supérieur.

## Chaînes de connexion PAM

- **SSH** (format public de la passerelle, identique au SDK) :
  `<user>#<subdomain>@[<compte cible>@]<cible>[:port][#<réseau>]@<subdomain>.ssh.<domaine>`.
- **RDP** (format documenté pour les clients RDP) :
  - ordinateur (`/v`) : `<subdomain>.rdp.<domaine>`, c'est-à-dire la passerelle elle-même ;
  - passerelle RD : `<subdomain>.rdp.<domaine>`, avec les identifiants et le jeton d'accès
    documentés de la passerelle (constantes non secrètes, voir `internal/launch/rdp.go`) ;
  - nom d'utilisateur (`/u`) :
    `secureaccess /i <user@suffixe> /s <subdomain> /a <cible> [/u compte /d domaine /p port /n réseau /v id-compte /e] /m` ;
  - mot de passe (`/p`) : le jeton MFA caching. `/m` indique que l'on fournit ce jeton au
    lieu du MFA.

  Le mode **« Fichier RDP généré par le PAM »** reste disponible.

## Diagnostic

Paramètres → Général → Diagnostic, désactivé par défaut :

- **Activer les journaux de diagnostic** : étapes des connexions PostgreSQL (`db-trace.log`), trace du RDP intégré (`rdp-trace.log` : canaux et
  capacités négociés, statistiques de mise à jour toutes les 3 s, envois clavier) et ouvertures
  SFTP (`sftp.log`, avec la sortie détaillée de `ssh -v`), dans le dossier de données ;
- **Ouvrir le dossier**, **Effacer les journaux** ;
- **Créer un rapport…** : un `.zip` (dans Téléchargements par défaut) avec les journaux,
  la version, le système et les paramètres, à joindre à un signalement.

Les journaux ne contiennent ni mot de passe ni clé, mais des noms d'utilisateurs, de machines
et de passerelles.

## Sécurité

- Certificats RDP : par défaut `/cert:deny` sur macOS et Linux, comme le recommande
  l'éditeur. La connexion est refusée si la passerelle n'est pas authentifiée par une autorité
  du système ; avec OpenSSL statique, les racines viennent du trousseau macOS ou du magasin
  Linux. Sous Windows, le défaut est `/cert:tofu` (confiance au premier usage).
- RDP intégré : le flux d'affichage n'écoute que sur `127.0.0.1` et exige un jeton aléatoire
  par session.
- Le mot de passe MFA caching est passé à FreeRDP via `/p:` (FreeRDP le masque dans la liste
  des processus après lecture). Il n'est jamais écrit sur disque.
- Clé SSH MFA caching :
  - moteur intégré **OpenSSH** (par défaut) : la clé est écrite dans un fichier temporaire
    `0600`, supprimé à la fin de la session ;
  - moteur **natif Go** : la clé reste en mémoire ;
  - terminal externe : la clé est supprimée au bout de 2 minutes ou à la fermeture de
    l'application.
- Les clés d'hôte des passerelles SSH sont épinglées (TOFU) dans
  `<config>/PAMDesktopManager/known_hosts`. Un changement de clé bloque la connexion.
- Dossiers partagés RDP : seuls le dossier d'échange et les dossiers choisis sont exposés aux
  sessions. Décochez le dossier d'échange pour n'en exposer aucun.
- La session PAM n'est pas persistée : une nouvelle authentification est demandée à
  chaque lancement.
- Le SDK envoie une télémétrie limitée. Pour la désactiver, définissez
  `IDSEC_DISABLE_TELEMETRY_COLLECTION=true`.
