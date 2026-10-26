# SIA Desktop Manager

Gestionnaire de connexions RDP / SSH « à la Remote Desktop Manager », adossé à
**CyberArk Secure Infrastructure Access (SIA)** :

- authentification sur CyberArk Identity Security Platform (mot de passe, push mobile,
  OTP/OATH, SMS, e-mail, appel, IdP fédéré SAML/OIDC) avec une interface graphique ;
- récupération automatique des machines accessibles (portail **CyberArk Access** : comptes
  vaultés et cibles ZSP) ;
- un double-clic ouvre la session :
  - **RDP** : FreeRDP est lancé avec le **mot de passe MFA caching** SIA (`DPA-RDP`)
    — ou, au choix, avec le fichier `.rdp` généré par SIA ;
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
internal/launch             FreeRDP (détection, arguments, suivi des processus), terminal externe
internal/sshterm            Sessions SSH intégrées (x/crypto/ssh, TOFU sur la passerelle)
internal/store              Paramètres et entrées locales (JSON dans le dossier de config)
frontend/                   React + TypeScript + xterm.js
```

Le SDK [`idsec-sdk-golang`](https://github.com/cyberark/idsec-sdk-golang) gère le MFA
interactif via des invites terminal, inutilisables dans une GUI. `internal/cyberark/identity.go`
rejoue donc le même dialogue Identity sous forme de machine à états. Le jeton plateforme
obtenu est ensuite injecté dans `auth.IdsecISPAuth`, puis tous les appels passent par le SDK :
`access/assets`, `sia/sso` et le refresh du jeton.

## Prérequis

| Outil | Version |
|---|---|
| Go | ≥ 1.25 |
| Node.js | ≥ 20 |
| Wails CLI | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` |
| Linux | `libgtk-3-dev libwebkit2gtk-4.1-dev` (build avec `-tags webkit2_41`) |

### FreeRDP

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
wails dev                                      # développement (rechargement à chaud)
wails build                                    # plateforme courante
wails build -platform windows/amd64            # Windows depuis macOS/Linux
wails build -platform linux/amd64 -tags webkit2_41   # sur une machine Linux
go test ./internal/...
```

Le workflow `.github/workflows/build.yml` produit les trois binaires (macOS universel,
Windows, Linux).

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
