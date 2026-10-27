# SIA Desktop Manager

Gestionnaire de connexions RDP / SSH « à la Remote Desktop Manager », adossé à
**CyberArk Secure Infrastructure Access (SIA)** :

- authentification sur CyberArk Identity Security Platform (mot de passe, push mobile,
  OTP/OATH, SMS, e-mail, appel, IdP fédéré SAML/OIDC) avec une interface graphique ;
- récupération automatique des machines accessibles (portail **CyberArk Access** : comptes
  vaultés et cibles ZSP) ;
- un double-clic ouvre la session :
  - **RDP** : la session s'affiche **dans un onglet de l'application** (libfreerdp
    intégrée). L'onglet peut être **détaché** dans une fenêtre séparée, puis rattaché, sans
    reconnexion. L'authentification utilise le **mot de passe MFA caching** SIA (`DPA-RDP`)
    ou le fichier `.rdp` généré par SIA. Le client FreeRDP externe reste disponible ;
  - **SSH** : un onglet terminal intégré (xterm.js) se connecte à la passerelle SIA avec la
    **clé SSH MFA caching**. Il utilise le client OpenSSH du système dans un pseudo-terminal
    (ou, au choix, le moteur natif Go). Un terminal externe est aussi possible ;
- entrées locales (cibles connues mais absentes du portail), dossiers, favoris, récents,
  recherche, thème sombre/clair.

Fonctionne sur macOS, Windows et Linux (Wails v2 + React).

## Architecture

```
main.go / app.go            Liaison Wails : API exposée à l'interface
internal/cyberark/identity  Dialogue MFA Identity (Start/AdvanceAuthentication) piloté par l'UI
internal/cyberark/client    Services du SDK idsec : Access assets, SIA SSO (mot de passe,
                            clé SSH, fichier RDP) – refresh du jeton géré par le SDK
internal/launch             Arguments FreeRDP, client FreeRDP externe, terminal externe
internal/rdpembed           RDP intégré : libfreerdp (cgo, tag « freerdp »), flux WebSocket local
frontend/src/rdp            Affichage <canvas>, clavier/souris, onglet et fenêtre détachée
internal/sshterm            Sessions SSH intégrées (x/crypto/ssh, TOFU sur la passerelle)
internal/store              Paramètres et entrées locales (JSON dans le dossier de config)
frontend/                   React + TypeScript + xterm.js
```

Le SDK [`idsec-sdk-golang`](https://github.com/cyberark/idsec-sdk-golang) gère le MFA
interactif via des invites terminal, inutilisables dans une GUI. `internal/cyberark/identity.go`
rejoue donc le même dialogue Identity sous forme de machine à états. Le jeton plateforme
obtenu est ensuite injecté dans `auth.IdsecISPAuth`, puis tous les appels passent par le SDK :
`access/assets`, `sia/sso` et le refresh du jeton.

### RDP intégré

```
libfreerdp (thread de session) ──images RGBA──▶ Session (copie de l'écran) ──WebSocket 127.0.0.1──▶ <canvas> (onglet)
          ▲                                                    │                       └─▶ <canvas> (fenêtre détachée)
          └──── clavier / souris / redimensionnement ◀─────────┘
```

- `shim.c` pilote le client FreeRDP 3. Il reprend l'analyseur de ligne de commande de FreeRDP,
  donc les mêmes options que le client externe (passerelle SIA, `/cert`, résolution
  dynamique…). Il remonte les rectangles modifiés, les curseurs, les messages de la
  passerelle et les erreurs.
- Le flux est servi sur `127.0.0.1`, protégé par un jeton aléatoire par session.
- Une fenêtre détachée est un second processus de l'application, ouvert sur le même flux.
  Le jeton lui est transmis par variable d'environnement, jamais dans la ligne de commande.
- La session reste dans le processus principal : détacher ou rattacher ne reconnecte pas.
- Clavier : les touches physiques sont envoyées en scancodes, donc la disposition (AZERTY…)
  est celle de la session Windows. Le bouton « Taper le presse-papiers » saisit un texte
  dans la session.
- Profil de session identique à celui de Remote Desktop Manager (moteur intégré **et** client
  `sdl-freerdp` externe, qui reçoivent les mêmes arguments). Il est relevé dans le code de RDM :
  couche `DevolutionsRdp` du fork FreeRDP de Devolutions, `RDPSession` et
  `EmbeddedFreeRDPAPIView` décompilés, et valeurs par défaut d'une fiche RDP :
  - pipeline graphique, RemoteFX progressif, **sans H.264** (option dans les paramètres) ;
  - effets visuels du profil « détection automatique » (glissement plein contenu, animations,
    composition), et un « profil allégé » en option pour les liaisons lentes ;
  - lissage des polices, compression RDP 6.1 (défaut FreeRDP) ;
  - TLS seul vers le proxy SIA (pas de NLA), TLS 1.2.
- Réactivité à travers la passerelle SIA (mesurée : 67 ms entre le geste et l'affichage du
  survol Windows, contre 50 ms pour RDM et plus d'une seconde auparavant) :
  - **correctif FreeRDP** (`scripts/patches/freerdp-rdg-nonblocking-read.patch`, appliqué par
    `build-freerdp.sh`). Via une RD Gateway, FreeRDP 3.32 attend le paquet suivant du serveur
    quand la boucle de session interroge le réseau sans données, ce qui gèle la session 1 à 2 s
    au repos. Le fork de Devolutions utilisé par RDM rend la main immédiatement. Le client
    `sdl-freerdp` 3.32 de Homebrew présente le même défaut ;
  - les saisies (souris, clavier, texte, redimensionnement) sont mises en file et envoyées par
    le thread de session lui-même, réveillé immédiatement, comme dans RDM. Écrire depuis un
    autre thread bloque derrière la lecture réseau de la passerelle ;
  - trace de diagnostic : créer le fichier `rdp-trace.on` dans le dossier de données de
    l'application. Les événements sont écrits dans `rdp-trace.log`.
- Netteté sur écran HiDPI (Retina) : comme RDM, la session intégrée est ouverte à la résolution
  physique de l'onglet (par exemple 2880×1720 au lieu de 1440×860) avec une mise à l'échelle
  Windows de 200 % (`/scale-desktop`, `/scale-device`, et la même échelle lors des
  redimensionnements). Chaque pixel distant est affiché sur un pixel de l'écran, aligné sur la
  grille. Le transport local (WebSocket, pixels bruts sans perte) n'altère pas l'image.
  L'option « Session intégrée en résolution logique » revient à l'ancien comportement : moins de
  pixels à transférer, mais l'image est agrandie et floue.
- Rendu, comme dans RDM :
  - FreeRDP dessine directement dans un tampon partagé avec Go ;
  - le rappel de fin d'image ne fait que transmettre la liste précise des rectangles modifiés
    (environ 15 µs, contre 2 ms pour l'ancienne copie) : l'accusé de réception d'image repart
    aussitôt vers le serveur, qui règle son débit dessus ;
  - le thread de session tourne en priorité interactive sur macOS ;
  - toutes les tuiles d'une image partent dans un seul message, dessiné d'un bloc au prochain
    rafraîchissement de l'écran : une image n'apparaît jamais à moitié peinte.
- Banc d'essai de l'affichage : `SIA_RDP_BENCH=1 "…/SIA Desktop Manager.app/Contents/MacOS/sia-desktop-manager"`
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
- Pas encore pris en charge en mode intégré : presse-papiers partagé, son,
  redirection de lecteurs. Utilisez le client externe si besoin.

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

Sous Windows, le workflow CI compile avec la chaîne MSYS2 UCRT64 et son paquet FreeRDP. Les
DLL sont copiées à côté de l'exécutable. Ce chemin n'a pas encore été validé sur un poste
Windows.

### Client FreeRDP externe (optionnel)

L'application cherche, dans l'ordre : le chemin configuré dans les paramètres, puis un client
**à côté de l'exécutable** (`./freerdp/…`, ou `Contents/Resources/freerdp/` dans le bundle
macOS), puis les emplacements standards et le `PATH`. Sont reconnus `sdl-freerdp3`,
`sdl-freerdp`, `xfreerdp3`, `xfreerdp`, ainsi que `wfreerdp.exe` sous Windows.

- macOS : `brew install freerdp` (fournit `sdl-freerdp`, sans XQuartz)
- Linux : `apt install freerdp3-sdl` (ou `freerdp2-x11`)
- Windows : déposer `sdl-freerdp3.exe` (ou `wfreerdp.exe`) et ses DLL dans un dossier
  `freerdp\` à côté de `sia-desktop-manager.exe`

## Compiler

```bash
export PKG_CONFIG=$PWD/scripts/pkg-config-static   # moteur RDP intégré (après build-freerdp.sh)
wails dev -tags freerdp                        # développement (rechargement à chaud)
wails build -tags freerdp                      # plateforme courante, RDP intégré
wails build -platform windows/amd64            # Windows depuis macOS (sans RDP intégré)
wails build -tags "freerdp webkit2_41"         # sur une machine Linux
go test ./internal/...                         # tests unitaires
go test -tags freerdp ./internal/rdpembed/     # RDP intégré, contre sfreerdp-server
```

Le workflow `.github/workflows/build.yml` produit les binaires macOS (arm64), Linux et
Windows, avec le moteur RDP intégré.

## Utilisation

1. Saisir son identifiant `prenom.nom@cyberark.cloud.12345` (le tenant est découvert
   automatiquement ; sinon, renseigner le sous-domaine dans « Options avancées »).
2. Valider le MFA demandé.
3. Les machines du portail CyberArk apparaissent dans l'arbre, groupées par domaine,
   plateforme, méthode d'accès ou réseau. Double-clic (ou Entrée) pour se connecter.
4. Le bouton **MFA caching** affiche ou copie le mot de passe MFA caching. Il permet aussi
   d'exporter la clé SSH, pour l'utiliser avec d'autres outils.

Raccourcis : `⌘/Ctrl+F` recherche, `F5` actualiser, `⌘/Ctrl+N` nouvelle entrée,
`⌘/Ctrl+Shift+W` fermer l'onglet SSH courant.

## Chaînes de connexion SIA

- **SSH** (format public SIA, identique au SDK) :
  `<user>#<subdomain>@[<compte cible>@]<cible>[:port][#<réseau>]@<subdomain>.ssh.<domaine>`.
- **RDP** (format de la documentation CyberArk
  [« Connect to a Windows target via an RDP client »](https://docs.cyberark.com/access/latest/en/content/privileged-access/end-user/dpa_connect-using-rdp-login-rdp-client.htm)) :
  - ordinateur (`/v`) : `<subdomain>.rdp.<domaine>`, c'est-à-dire la passerelle elle-même ;
  - passerelle RD : `<subdomain>.rdp.<domaine>`, utilisateur `secureaccess@cyberark`,
    mot de passe `cyberark`, jeton d'accès `secureaccess` (constantes documentées, non
    secrètes) ;
  - nom d'utilisateur (`/u`) :
    `secureaccess /i <user@suffixe> /s <subdomain> /a <cible> [/u compte /d domaine /p port /n réseau /v id-compte /e] /m` ;
  - mot de passe (`/p`) : le jeton MFA caching. `/m` indique que l'on fournit ce jeton au
    lieu du MFA.

  Le mode **« Fichier RDP généré par SIA »** reste disponible.

## Sécurité

- Certificats RDP : par défaut `/cert:deny` sur macOS et Linux, comme le recommande
  CyberArk. La connexion est refusée si la passerelle n'est pas authentifiée par une autorité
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
  `<config>/SIADesktopManager/known_hosts`. Un changement de clé bloque la connexion.
- La session CyberArk n'est pas persistée : une nouvelle authentification est demandée à
  chaque lancement.
- Le SDK envoie une télémétrie limitée. Pour la désactiver, définissez
  `IDSEC_DISABLE_TELEMETRY_COLLECTION=true`.
