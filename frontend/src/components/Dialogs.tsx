import { ReactNode, useEffect, useState } from 'react';
import { Check, Copy, Eye, EyeOff, FolderOpen, FolderPlus, FolderSearch, Loader2, Monitor, RefreshCw, SquareTerminal, X } from 'lucide-react';
import { api, Connection, ConnectionInfo, Entry, errorMessage, Settings } from '../api';
import { useToast } from './Toasts';

export function Modal({ title, onClose, children, footer, wide }: { title: string; onClose: () => void; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('keydown', k);
    return () => window.removeEventListener('keydown', k);
  }, [onClose]);
  return (
    <div className="modal-backdrop" onMouseDown={onClose}>
      <div className={`modal ${wide ? 'wide' : ''}`} onMouseDown={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose}><X size={18} /></button>
        </div>
        <div className="modal-body">{children}</div>
        {footer && <div className="modal-footer">{footer}</div>}
      </div>
    </div>
  );
}

function CopyField({ label, value, secret }: { label: string; value: string; secret?: boolean }) {
  const [shown, setShown] = useState(!secret);
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    await api.copy(value);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };
  return (
    <label className="field">
      <span>{label}</span>
      <div className="copy-field">
        <input readOnly value={shown ? value : '•'.repeat(Math.min(value.length, 32))} className="mono" />
        {secret && (
          <button type="button" className="icon-btn" onClick={() => setShown(!shown)} title={shown ? 'Masquer' : 'Afficher'}>
            {shown ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
        )}
        <button type="button" className="icon-btn" onClick={copy} title="Copier">
          {copied ? <Check size={16} className="ok" /> : <Copy size={16} />}
        </button>
      </div>
    </label>
  );
}

// ------------------------------------------------------------------ MFA caching password

export function MfaPasswordDialog({ onClose }: { onClose: () => void }) {
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const toast = useToast();

  const load = async () => {
    setBusy(true);
    setError('');
    try {
      setPassword(await api.mfaPassword());
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    load();
  }, []);

  const saveKey = async () => {
    try {
      const path = await api.saveMfaKey();
      if (path) toast('success', 'Clé SSH enregistrée', path);
    } catch (e) {
      toast('error', 'Clé SSH MFA caching', errorMessage(e));
    }
  };

  return (
    <Modal
      title="Jetons MFA caching PAM"
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={saveKey}>Exporter la clé SSH…</button>
          <span className="spacer" />
          <button className="btn" onClick={load} disabled={busy}>
            <RefreshCw size={15} className={busy ? 'spin' : ''} /> Nouveau mot de passe
          </button>
          <button className="btn primary" onClick={onClose}>Fermer</button>
        </>
      }
    >
      <p className="muted">
        Mot de passe à usage RDP généré par le PAM à partir de votre session authentifiée (MFA caching). Il permet de se connecter
        avec n'importe quel client RDP sans repasser par le MFA, pendant sa durée de validité.
      </p>
      {busy && !password && <div className="center-pad"><Loader2 className="spin" /></div>}
      {password && <CopyField label="Mot de passe MFA caching (DPA-RDP)" value={password} secret />}
      {error && <div className="alert error">{error}</div>}
    </Modal>
  );
}

// ------------------------------------------------------------------ connection strings

export function ConnectionInfoDialog({ conn, onClose }: { conn: Connection; onClose: () => void }) {
  const [info, setInfo] = useState<ConnectionInfo | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    api.connectionInfo(conn.id).then(setInfo).catch((e) => setError(errorMessage(e)));
  }, [conn.id]);
  return (
    <Modal title={`Connexion PAM — ${conn.name}`} onClose={onClose} footer={<button className="btn primary" onClick={onClose}>Fermer</button>}>
      {!info && !error && <div className="center-pad"><Loader2 className="spin" /></div>}
      {error && <div className="alert error">{error}</div>}
      {info && (
        <>
          <p className="muted">
            {info.protocol === 'ssh'
              ? 'Utilisez ces paramètres avec votre client SSH et la clé SSH MFA caching.'
              : 'Utilisez ces paramètres avec votre client RDP et le mot de passe MFA caching.'}
          </p>
          {info.protocol === 'ssh' ? (
            <CopyField label="Passerelle SSH PAM" value={info.port ? `${info.host}:${info.port}` : info.host} />
          ) : (
            <>
              {info.gateway && <CopyField label="Passerelle Bureau à distance (RD Gateway)" value={info.gateway} />}
              <CopyField label="Ordinateur" value={info.host} />
            </>
          )}
          <CopyField label="Nom d'utilisateur (chaîne de connexion)" value={info.username} />
          <CopyField label="Ligne de commande" value={info.command} />
        </>
      )}
    </Modal>
  );
}

// ------------------------------------------------------------------ local entry editor

export function EntryDialog({ entry, folders, onClose, onSaved }: { entry: Entry; folders: string[]; onClose: () => void; onSaved: (e: Entry) => void }) {
  const [e, setE] = useState<Entry>(entry);
  const [error, setError] = useState('');
  const set = <K extends keyof Entry>(k: K, v: Entry[K]) => setE({ ...e, [k]: v });

  const save = async () => {
    try {
      onSaved(await api.saveEntry(e));
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <Modal
      title={entry.id ? 'Modifier l\'entrée' : 'Nouvelle entrée'}
      onClose={onClose}
      footer={
        <>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Annuler</button>
          <button className="btn primary" onClick={save}>Enregistrer</button>
        </>
      }
    >
      <div className="segmented big">
        <button className={e.protocol === 'rdp' ? 'on' : ''} onClick={() => set('protocol', 'rdp')}>
          <Monitor size={16} /> RDP
        </button>
        <button className={e.protocol === 'ssh' ? 'on' : ''} onClick={() => set('protocol', 'ssh')}>
          <SquareTerminal size={16} /> SSH
        </button>
      </div>
      <div className="form-grid">
        <label className="field span2">
          <span>Nom</span>
          <input autoFocus value={e.name} onChange={(x) => set('name', x.target.value)} placeholder="Serveur de fichiers" />
        </label>
        <label className="field">
          <span>Adresse de la cible *</span>
          <input value={e.address} onChange={(x) => set('address', x.target.value)} placeholder="srv01.corp.local ou 10.0.0.12" spellCheck={false} />
        </label>
        <label className="field">
          <span>Port</span>
          <input type="number" value={e.port || ''} onChange={(x) => set('port', parseInt(x.target.value) || 0)} placeholder={e.protocol === 'rdp' ? '3389' : '22'} />
        </label>
        <label className="field">
          <span>Compte cible <em className="muted">(vide = ZSP)</em></span>
          <input value={e.targetUser} onChange={(x) => set('targetUser', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>Domaine</span>
          <input value={e.domain} onChange={(x) => set('domain', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>Nom du réseau PAM</span>
          <input value={e.networkName} onChange={(x) => set('networkName', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>Dossier <em className="muted">(ex : Prod/Linux)</em></span>
          <input list="folders" value={e.folder} onChange={(x) => set('folder', x.target.value)} />
          <datalist id="folders">{folders.map((f) => <option key={f} value={f} />)}</datalist>
        </label>
        <label className="field span2">
          <span>Description</span>
          <textarea rows={3} value={e.description} onChange={(x) => set('description', x.target.value)} />
        </label>
      </div>
      {error && <div className="alert error">{error}</div>}
    </Modal>
  );
}

// ------------------------------------------------------------------ settings

type Tab = 'general' | 'rdp' | 'ssh' | 'about';

export function SettingsDialog({ settings, version, rdpEmbedded, onClose, onSaved }: { settings: Settings; version: string; rdpEmbedded: boolean; onClose: () => void; onSaved: (s: Settings) => void }) {
  const [s, setS] = useState<Settings>(settings);
  const [tab, setTab] = useState<Tab>('general');
  const [detect, setDetect] = useState<{ ok: boolean; text: string } | null>(null);
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS({ ...s, [k]: v });
  const toast = useToast();

  const runDetect = async (path: string) => {
    try {
      setDetect({ ok: true, text: await api.detectFreeRDP(path) });
    } catch (e) {
      setDetect({ ok: false, text: errorMessage(e) });
    }
  };
  useEffect(() => {
    runDetect(settings.freerdpPath);
  }, []);

  const save = async () => {
    try {
      await api.saveSettings(s);
      onSaved(s);
    } catch (e) {
      toast('error', 'Paramètres', errorMessage(e));
    }
  };

  const reset = async () => {
    const d = await api.defaultSettings();
    setS({ ...d, lastUsername: s.lastUsername, tenantSubdomain: s.tenantSubdomain, identityUrl: s.identityUrl });
  };

  const browse = async () => {
    const p = await api.browseFile('Sélectionner le client FreeRDP');
    if (p) {
      set('freerdpPath', p);
      runDetect(p);
    }
  };

  return (
    <Modal
      wide
      title="Paramètres"
      onClose={onClose}
      footer={
        <>
          <button className="btn ghost" onClick={reset}>Valeurs par défaut</button>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Annuler</button>
          <button className="btn primary" onClick={save}>Enregistrer</button>
        </>
      }
    >
      <div className="settings">
        <nav className="settings-nav">
          {(
            [
              ['general', 'Général'],
              ['rdp', 'RDP / FreeRDP'],
              ['ssh', 'SSH / Terminal'],
              ['about', 'À propos'],
            ] as [Tab, string][]
          ).map(([k, l]) => (
            <button key={k} className={tab === k ? 'on' : ''} onClick={() => setTab(k)}>{l}</button>
          ))}
        </nav>
        <div className="settings-body">
          {tab === 'general' && (
            <>
              <h4>Apparence</h4>
              <div className="field">
                <span>Thème</span>
                <div className="segmented">
                  <button className={s.theme === 'dark' ? 'on' : ''} onClick={() => set('theme', 'dark')}>Sombre</button>
                  <button className={s.theme === 'light' ? 'on' : ''} onClick={() => set('theme', 'light')}>Clair</button>
                </div>
              </div>
              <label className="field">
                <span>Regrouper les machines PAM par</span>
                <select value={s.groupBy} onChange={(e) => set('groupBy', e.target.value as Settings['groupBy'])}>
                  <option value="domain">Domaine</option>
                  <option value="platform">Plateforme / OS</option>
                  <option value="access">Méthode d'accès (vaulté / ZSP)</option>
                  <option value="network">Réseau PAM</option>
                  <option value="none">Aucun regroupement</option>
                </select>
              </label>
              <h4>Tenant PAM</h4>
              <label className="field">
                <span>Sous-domaine du tenant (optionnel)</span>
                <input value={s.tenantSubdomain} onChange={(e) => set('tenantSubdomain', e.target.value)} spellCheck={false} />
              </label>
              <label className="field">
                <span>URL du service d'identité (optionnel)</span>
                <input value={s.identityUrl} onChange={(e) => set('identityUrl', e.target.value)} placeholder="https://abc1234.id.domaine" spellCheck={false} />
              </label>
            </>
          )}

          {tab === 'rdp' && (
            <>
              <h4>Affichage des sessions</h4>
              <div className="segmented">
                <button className={s.rdpClient !== 'external' && rdpEmbedded ? 'on' : ''} disabled={!rdpEmbedded} onClick={() => set('rdpClient', 'embedded')}>
                  Dans l'application (FreeRDP intégré)
                </button>
                <button className={s.rdpClient === 'external' || !rdpEmbedded ? 'on' : ''} onClick={() => set('rdpClient', 'external')}>
                  Fenêtre FreeRDP externe
                </button>
              </div>
              {!rdpEmbedded && <p className="hint">Cette version a été compilée sans le moteur FreeRDP intégré (option <code>-tags freerdp</code>).</p>}
              {rdpEmbedded && s.rdpClient !== 'external' && (
                <p className="hint">Les sessions s'ouvrent dans un onglet et peuvent être détachées dans une fenêtre séparée sans reconnexion.</p>
              )}

              <h4>Client FreeRDP externe</h4>
              <label className="field">
                <span>Chemin du client (vide = détection automatique)</span>
                <div className="copy-field">
                  <input value={s.freerdpPath} onChange={(e) => set('freerdpPath', e.target.value)} placeholder="sdl-freerdp3 / xfreerdp / wfreerdp.exe" spellCheck={false} />
                  <button type="button" className="icon-btn" onClick={browse} title="Parcourir"><FolderSearch size={16} /></button>
                  <button type="button" className="icon-btn" onClick={() => runDetect(s.freerdpPath)} title="Détecter"><RefreshCw size={16} /></button>
                </div>
              </label>
              {detect && <div className={`alert ${detect.ok ? 'success' : 'error'}`}>{detect.text}</div>}

              <h4>Authentification PAM</h4>
              <div className="field">
                <span>Mode de connexion</span>
                <div className="segmented">
                  <button className={s.rdpMode === 'password' ? 'on' : ''} onClick={() => set('rdpMode', 'password')}>Mot de passe MFA caching</button>
                  <button className={s.rdpMode === 'rdpfile' ? 'on' : ''} onClick={() => set('rdpMode', 'rdpfile')}>Fichier RDP généré par le PAM</button>
                </div>
              </div>
              {s.rdpMode === 'password' ? (
                <div className="form-grid">
                  <label className="field span2">
                    <span>Passerelle RDP PAM</span>
                    <input className="mono" value={s.rdpGatewayHost} onChange={(e) => set('rdpGatewayHost', e.target.value)} spellCheck={false} />
                  </label>
                  <p className="hint span2">
                    Nom d'utilisateur généré : <code>secureaccess /i &lt;vous&gt; /s &lt;tenant&gt; /a &lt;cible&gt; [/u compte /d domaine /n réseau /v id] /m</code>,
                    mot de passe : jeton MFA caching. La passerelle est authentifiée avec ses identifiants documentés.
                  </p>
                  <label className="check span2">
                    <input type="checkbox" checked={s.rdpElevated} onChange={(e) => set('rdpElevated', e.target.checked)} />
                    Élévation juste-à-temps (/e, comptes vaultés)
                  </label>
                </div>
              ) : (
                <label className="check">
                  <input type="checkbox" checked={s.rdpElevated} onChange={(e) => set('rdpElevated', e.target.checked)} />
                  Demander des privilèges élevés (ZSP)
                </label>
              )}

              <h4>Codec graphique</h4>
              <div className="segmented">
                <button className={s.rdpCodec !== 'h264' ? 'on' : ''} onClick={() => set('rdpCodec', 'rfx')}>RemoteFX progressif (recommandé)</button>
                <button className={s.rdpCodec === 'h264' ? 'on' : ''} onClick={() => set('rdpCodec', 'h264')}>H.264 / AVC444</button>
              </div>
              <p className="hint">
                Pipeline graphique RemoteFX sans H.264, effets visuels de la détection
                automatique, TLS 1.2. H.264 réduit la bande passante mais charge davantage le proxy PAM et le décodage.
              </p>
              <label className="check">
                <input type="checkbox" checked={s.rdpLightProfile} onChange={(e) => set('rdpLightProfile', e.target.checked)} /> Profil allégé
                (sans glissement de fenêtre plein contenu, animations ni composition) pour les liaisons lentes
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpNla} onChange={(e) => set('rdpNla', e.target.checked)} /> Authentification NLA (CredSSP) — désactivée pour la passerelle PAM
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpNoHiDpi} onChange={(e) => set('rdpNoHiDpi', e.target.checked)} /> Session intégrée en résolution logique
                (moins de pixels à transférer, mais rendu flou sur écran HiDPI)
              </label>

              <h4>Lecteurs et fichiers</h4>
              <label className="check">
                <input type="checkbox" checked={s.rdpDropFolder} onChange={(e) => set('rdpDropFolder', e.target.checked)} /> Dossier d'échange : les fichiers
                glissés sur une session y sont copiés, visible dans Windows sous <code>\\tsclient\Transferts</code>
              </label>
              {s.rdpDropFolder && (
                <div className="drive-row">
                  <input value={s.rdpDropDir} onChange={(e) => set('rdpDropDir', e.target.value)} placeholder="~/PAM Transferts (par défaut)" spellCheck={false} />
                  <button className="btn small" onClick={async () => { const p = await api.browseFolder("Dossier d'échange"); if (p) set('rdpDropDir', p); }}>
                    <FolderOpen size={14} /> Parcourir
                  </button>
                </div>
              )}
              <p className="hint">Dossiers locaux partagés avec les sessions (accessibles dans Windows sous <code>\\tsclient\&lt;nom&gt;</code>) :</p>
              {(s.rdpDrives || []).map((d, i) => (
                <div className="drive-row" key={i}>
                  <input className="drive-name" value={d.name} placeholder="Nom" onChange={(e) => set('rdpDrives', (s.rdpDrives || []).map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))} spellCheck={false} />
                  <input value={d.path} placeholder="Chemin du dossier" onChange={(e) => set('rdpDrives', (s.rdpDrives || []).map((x, j) => (j === i ? { ...x, path: e.target.value } : x)))} spellCheck={false} />
                  <button className="icon-btn small" title="Retirer" onClick={() => set('rdpDrives', (s.rdpDrives || []).filter((_, j) => j !== i))}>
                    <X size={14} />
                  </button>
                </div>
              ))}
              <button
                className="btn small"
                onClick={async () => {
                  const p = await api.browseFolder('Dossier à partager avec les sessions RDP');
                  if (!p) return;
                  const name = p.split(/[\\/]/).filter(Boolean).pop() || 'Dossier';
                  set('rdpDrives', [...(s.rdpDrives || []), { name, path: p }]);
                }}
              >
                <FolderPlus size={14} /> Ajouter un dossier partagé
              </button>

              <h4>Affichage</h4>
              <label className="check">
                <input type="checkbox" checked={s.rdpFullscreen} onChange={(e) => set('rdpFullscreen', e.target.checked)} /> Plein écran
              </label>
              {!s.rdpFullscreen && (
                <div className="form-grid">
                  <label className="field">
                    <span>Largeur</span>
                    <input type="number" value={s.rdpWidth} onChange={(e) => set('rdpWidth', parseInt(e.target.value) || 0)} />
                  </label>
                  <label className="field">
                    <span>Hauteur</span>
                    <input type="number" value={s.rdpHeight} onChange={(e) => set('rdpHeight', parseInt(e.target.value) || 0)} />
                  </label>
                </div>
              )}
              <label className="check">
                <input type="checkbox" checked={s.rdpDynamicResolution} onChange={(e) => set('rdpDynamicResolution', e.target.checked)} /> Résolution dynamique
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpClipboard} onChange={(e) => set('rdpClipboard', e.target.checked)} /> Presse-papiers partagé
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpIgnoreCert} onChange={(e) => set('rdpIgnoreCert', e.target.checked)} /> Ignorer les erreurs de certificat (déconseillé)
              </label>
              <label className="field">
                <span>Arguments FreeRDP supplémentaires</span>
                <input className="mono" value={s.freerdpExtraArgs} onChange={(e) => set('freerdpExtraArgs', e.target.value)} placeholder="/sound /microphone /drive:home,/Users/moi" spellCheck={false} />
              </label>
            </>
          )}

          {tab === 'ssh' && (
            <>
              <h4>Ouverture des sessions SSH</h4>
              <div className="segmented">
                <button className={s.sshMode === 'embedded' ? 'on' : ''} onClick={() => set('sshMode', 'embedded')}>Onglet intégré</button>
                <button className={s.sshMode === 'external' ? 'on' : ''} onClick={() => set('sshMode', 'external')}>Terminal externe (OpenSSH)</button>
              </div>
              {s.sshMode === 'embedded' ? (
                <>
                <div className="field">
                  <span>Moteur SSH des onglets</span>
                  <div className="segmented">
                    <button className={s.sshEngine !== 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'openssh')}>OpenSSH du système (recommandé)</button>
                    <button className={s.sshEngine === 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'native')}>Natif (Go)</button>
                  </div>
                </div>
                {s.sshEngine !== 'native' && (
                  <label className="field">
                    <span>Exécutable ssh</span>
                    <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
                  </label>
                )}
                <div className="form-grid">
                  <label className="field">
                    <span>Taille de police</span>
                    <input type="number" min={8} max={32} value={s.terminalFontSize} onChange={(e) => set('terminalFontSize', parseInt(e.target.value) || 14)} />
                  </label>
                  <label className="field">
                    <span>Police</span>
                    <input value={s.terminalFont} onChange={(e) => set('terminalFont', e.target.value)} />
                  </label>
                </div>
                </>
              ) : (
                <>
                  <label className="field">
                    <span>Exécutable ssh</span>
                    <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
                  </label>
                  <label className="field">
                    <span>Commande de terminal personnalisée (vide = terminal du système)</span>
                    <input className="mono" value={s.sshTerminal} onChange={(e) => set('sshTerminal', e.target.value)} placeholder="wezterm start -- {ssh}" spellCheck={false} />
                  </label>
                  <p className="hint"><code>{'{ssh}'}</code> est remplacé par la commande ssh complète, <code>{'{title}'}</code> par le nom de la connexion.</p>
                </>
              )}
            </>
          )}

          {tab === 'about' && (
            <div className="about">
              <h3>PAM Desktop Manager <span className="muted">v{version}</span></h3>
              <p>Gestionnaire de connexions RDP et SSH s'appuyant sur la passerelle PAM.</p>
              <ul>
                <li>Authentification MFA (IdP fédéré possible)</li>
                <li>Inventaire des machines via le portail PAM</li>
                <li>Mot de passe et clé SSH MFA caching fournis par le PAM</li>
                <li>Bureau à distance via FreeRDP, terminal via xterm.js</li>
              </ul>
              <p className="muted">Basé sur Wails et FreeRDP.</p>
            </div>
          )}
        </div>
      </div>
    </Modal>
  );
}
