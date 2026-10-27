import { ReactNode, useEffect, useState } from 'react';
import { Check, Copy, Database as DatabaseIcon, Eye, EyeOff, FileArchive, FolderOpen, FolderPlus, FolderSearch, Loader2, Monitor, RefreshCw, SquareTerminal, Trash2, X } from 'lucide-react';
import { api, Connection, ConnectionInfo, Entry, errorMessage, Settings } from '../api';
import { useToast } from './Toasts';
import { defaultPort } from './icons';
import { LANGUAGES, t } from '../i18n';
import { resolutionMode } from '../rdp/resolution';

/** Inserts elements into a translated sentence in place of its {name} placeholders. */
function markup(text: string, nodes: Record<string, ReactNode>): ReactNode {
  return text.split(/(\{\w+\})/).map((part, i) => {
    const m = /^\{(\w+)\}$/.exec(part);
    return m && m[1] in nodes ? <span key={i}>{nodes[m[1]]}</span> : part;
  });
}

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
          <button type="button" className="icon-btn" onClick={() => setShown(!shown)} title={shown ? t('Masquer') : t('Afficher')}>
            {shown ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
        )}
        <button type="button" className="icon-btn" onClick={copy} title={t('Copier')}>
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
      if (path) toast('success', t('Clé SSH enregistrée'), path);
    } catch (e) {
      toast('error', t('Clé SSH MFA caching'), errorMessage(e));
    }
  };

  return (
    <Modal
      title={t('Jetons MFA caching PAM')}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={saveKey}>{t('Exporter la clé SSH…')}</button>
          <span className="spacer" />
          <button className="btn" onClick={load} disabled={busy}>
            <RefreshCw size={15} className={busy ? 'spin' : ''} /> {t('Nouveau mot de passe')}
          </button>
          <button className="btn primary" onClick={onClose}>{t('Fermer')}</button>
        </>
      }
    >
      <p className="muted">
        {t("Mot de passe à usage RDP généré par le PAM à partir de votre session authentifiée (MFA caching). Il permet de se connecter avec n'importe quel client RDP sans repasser par le MFA, pendant sa durée de validité.")}
      </p>
      {busy && !password && <div className="center-pad"><Loader2 className="spin" /></div>}
      {password && <CopyField label={t('Mot de passe MFA caching (DPA-RDP)')} value={password} secret />}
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
    <Modal title={t('Connexion PAM — {name}', { name: conn.name })} onClose={onClose} footer={<button className="btn primary" onClick={onClose}>{t('Fermer')}</button>}>
      {!info && !error && <div className="center-pad"><Loader2 className="spin" /></div>}
      {error && <div className="alert error">{error}</div>}
      {info && (
        <>
          <p className="muted">
            {info.protocol === 'ssh'
              ? t('Utilisez ces paramètres avec votre client SSH et la clé SSH MFA caching.')
              : info.protocol === 'postgres'
                ? t('Utilisez ces paramètres avec votre client PostgreSQL ; le mot de passe est le jeton MFA caching de base de données.')
                : t('Utilisez ces paramètres avec votre client RDP et le mot de passe MFA caching.')}
          </p>
          {info.protocol === 'postgres' ? (
            <CopyField label={t('Proxy PostgreSQL PAM')} value={`${info.host}:${info.port}`} />
          ) : info.protocol === 'ssh' ? (
            <CopyField label={t('Passerelle SSH PAM')} value={info.port ? `${info.host}:${info.port}` : info.host} />
          ) : (
            <>
              {info.gateway && <CopyField label={t('Passerelle Bureau à distance (RD Gateway)')} value={info.gateway} />}
              <CopyField label={t('Ordinateur')} value={info.host} />
            </>
          )}
          <CopyField label={t("Nom d'utilisateur (chaîne de connexion)")} value={info.username} />
          <CopyField label={t('Ligne de commande')} value={info.command} />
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
      title={entry.id ? t('Modifier l\'entrée') : t('Nouvelle entrée')}
      onClose={onClose}
      footer={
        <>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>{t('Annuler')}</button>
          <button className="btn primary" onClick={save}>{t('Enregistrer')}</button>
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
        <button className={e.protocol === 'postgres' ? 'on' : ''} onClick={() => set('protocol', 'postgres')}>
          <DatabaseIcon size={16} /> PostgreSQL
        </button>
      </div>
      <div className="form-grid">
        <label className="field span2">
          <span>{t('Nom')}</span>
          <input autoFocus value={e.name} onChange={(x) => set('name', x.target.value)} placeholder={t('Serveur de fichiers')} />
        </label>
        <label className="field">
          <span>{t('Adresse de la cible *')}</span>
          <input value={e.address} onChange={(x) => set('address', x.target.value)} placeholder={t('srv01.corp.local ou 10.0.0.12')} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('Port')}</span>
          <input type="number" value={e.port || ''} onChange={(x) => set('port', parseInt(x.target.value) || 0)} placeholder={String(defaultPort(e.protocol))} />
        </label>
        <label className="field">
          <span>{t('Compte cible')} <em className="muted">{t('(vide = ZSP)')}</em></span>
          <input value={e.targetUser} onChange={(x) => set('targetUser', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('Domaine')}</span>
          <input value={e.domain} onChange={(x) => set('domain', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('Nom du réseau PAM')}</span>
          <input value={e.networkName} onChange={(x) => set('networkName', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('Dossier')} <em className="muted">{t('(ex : Prod/Linux)')}</em></span>
          <input list="folders" value={e.folder} onChange={(x) => set('folder', x.target.value)} />
          <datalist id="folders">{folders.map((f) => <option key={f} value={f} />)}</datalist>
        </label>
        <label className="field span2">
          <span>{t('Description')}</span>
          <textarea rows={3} value={e.description} onChange={(x) => set('description', x.target.value)} />
        </label>
      </div>
      {error && <div className="alert error">{error}</div>}
    </Modal>
  );
}

// ------------------------------------------------------------------ settings

type Tab = 'general' | 'rdp' | 'ssh' | 'db' | 'about';

export function SettingsDialog({ settings, version, rdpEmbedded, onClose, onSaved }: { settings: Settings; version: string; rdpEmbedded: boolean; onClose: () => void; onSaved: (s: Settings) => void }) {
  const [s, setS] = useState<Settings>(settings);
  const [tab, setTab] = useState<Tab>('general');
  const [detect, setDetect] = useState<{ ok: boolean; text: string } | null>(null);
  const [kbd, setKbd] = useState<{ layouts: { id: number; name: string }[]; detected: number }>({ layouts: [], detected: 0 });
  useEffect(() => {
    api.keyboardInfo().then(setKbd).catch(() => {});
  }, []);
  const layoutName = (id: number) => kbd.layouts.find((l) => l.id === id)?.name || `0x${id.toString(16).toUpperCase().padStart(8, '0')}`;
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
      toast('error', t('Paramètres'), errorMessage(e));
    }
  };

  const reset = async () => {
    const d = await api.defaultSettings();
    setS({ ...d, lastUsername: s.lastUsername, tenantSubdomain: s.tenantSubdomain, identityUrl: s.identityUrl });
  };

  const browse = async () => {
    const p = await api.browseFile(t('Sélectionner le client FreeRDP'));
    if (p) {
      set('freerdpPath', p);
      runDetect(p);
    }
  };

  return (
    <Modal
      wide
      title={t('Paramètres')}
      onClose={onClose}
      footer={
        <>
          <button className="btn ghost" onClick={reset}>{t('Valeurs par défaut')}</button>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>{t('Annuler')}</button>
          <button className="btn primary" onClick={save}>{t('Enregistrer')}</button>
        </>
      }
    >
      <div className="settings">
        <nav className="settings-nav">
          {(
            [
              ['general', t('Général')],
              ['rdp', 'RDP / FreeRDP'],
              ['ssh', t('SSH / Terminal')],
              ['db', t('Bases de données')],
              ['about', t('À propos')],
            ] as [Tab, string][]
          ).map(([k, l]) => (
            <button key={k} className={tab === k ? 'on' : ''} onClick={() => setTab(k)}>{l}</button>
          ))}
        </nav>
        <div className="settings-body">
          {tab === 'general' && (
            <>
              <h4>{t('Apparence')}</h4>
              <label className="field">
                <span>{t('Langue')}</span>
                <select value={s.language || ''} onChange={(e) => set('language', e.target.value)}>
                  <option value="">{t('Langue du système')}</option>
                  {LANGUAGES.map((l) => (
                    <option key={l.code} value={l.code}>{l.label}</option>
                  ))}
                </select>
              </label>
              <div className="field">
                <span>{t('Thème')}</span>
                <div className="segmented">
                  <button className={s.theme === 'dark' ? 'on' : ''} onClick={() => set('theme', 'dark')}>{t('Sombre')}</button>
                  <button className={s.theme === 'light' ? 'on' : ''} onClick={() => set('theme', 'light')}>{t('Clair')}</button>
                </div>
              </div>
              <label className="field">
                <span>{t('Regrouper les machines PAM par')}</span>
                <select value={s.groupBy} onChange={(e) => set('groupBy', e.target.value as Settings['groupBy'])}>
                  <option value="domain">{t('Domaine')}</option>
                  <option value="platform">{t('Plateforme / OS')}</option>
                  <option value="access">{t("Méthode d'accès (vaulté / ZSP)")}</option>
                  <option value="network">{t('Réseau PAM')}</option>
                  <option value="none">{t('Aucun regroupement')}</option>
                </select>
              </label>
              <h4>{t('Tenant PAM')}</h4>
              <label className="field">
                <span>{t('Sous-domaine du tenant (optionnel)')}</span>
                <input value={s.tenantSubdomain} onChange={(e) => set('tenantSubdomain', e.target.value)} spellCheck={false} />
              </label>
              <label className="field">
                <span>{t("URL du service d'identité (optionnel)")}</span>
                <input value={s.identityUrl} onChange={(e) => set('identityUrl', e.target.value)} placeholder="https://abc1234.id.domaine" spellCheck={false} />
              </label>

              <h4>{t('Diagnostic')}</h4>
              <label className="check">
                <input type="checkbox" checked={!!s.diagnostics} onChange={(e) => set('diagnostics', e.target.checked)} />{' '}
                {t('Activer les journaux de diagnostic (sessions RDP intégrées, ouvertures SFTP)')}
              </label>
              <p className="hint">
                {t('À activer pour reproduire un problème, puis à joindre au rapport. Les journaux ne contiennent ni mot de passe ni clé, mais des noms d’utilisateurs, de machines et de passerelles. Ils grossissent pendant les sessions : désactivez-les ensuite.')}
              </p>
              <div className="drive-row">
                <button className="btn small" onClick={() => api.openLogsFolder()}>
                  <FolderOpen size={14} /> {t('Ouvrir le dossier')}
                </button>
                <button
                  className="btn small"
                  onClick={() =>
                    api
                      .clearLogs()
                      .then(() => toast('success', t('Journaux effacés')))
                      .catch((e) => toast('error', t('Diagnostic'), errorMessage(e)))
                  }
                >
                  <Trash2 size={14} /> {t('Effacer les journaux')}
                </button>
                <button
                  className="btn small"
                  onClick={() =>
                    api
                      .createDiagnosticReport()
                      .then((path) => path && toast('success', t('Rapport de diagnostic créé'), path))
                      .catch((e) => toast('error', t('Diagnostic'), errorMessage(e)))
                  }
                >
                  <FileArchive size={14} /> {t('Créer un rapport…')}
                </button>
              </div>
            </>
          )}

          {tab === 'rdp' && (
            <>
              <h4>{t('Affichage des sessions')}</h4>
              <div className="segmented">
                <button className={s.rdpClient !== 'external' && rdpEmbedded ? 'on' : ''} disabled={!rdpEmbedded} onClick={() => set('rdpClient', 'embedded')}>
                  {t("Dans l'application (FreeRDP intégré)")}
                </button>
                <button className={s.rdpClient === 'external' || !rdpEmbedded ? 'on' : ''} onClick={() => set('rdpClient', 'external')}>
                  {t('Fenêtre FreeRDP externe')}
                </button>
              </div>
              {!rdpEmbedded && <p className="hint">{markup(t('Cette version a été compilée sans le moteur FreeRDP intégré (option {option}).'), { option: <code>-tags freerdp</code> })}</p>}
              {rdpEmbedded && s.rdpClient !== 'external' && (
                <p className="hint">{t("Les sessions s'ouvrent dans un onglet et peuvent être détachées dans une fenêtre séparée sans reconnexion.")}</p>
              )}

              <h4>{t('Client FreeRDP externe')}</h4>
              <label className="field">
                <span>{t('Chemin du client (vide = détection automatique)')}</span>
                <div className="copy-field">
                  <input value={s.freerdpPath} onChange={(e) => set('freerdpPath', e.target.value)} placeholder="sdl-freerdp3 / xfreerdp / wfreerdp.exe" spellCheck={false} />
                  <button type="button" className="icon-btn" onClick={browse} title={t('Parcourir')}><FolderSearch size={16} /></button>
                  <button type="button" className="icon-btn" onClick={() => runDetect(s.freerdpPath)} title={t('Détecter')}><RefreshCw size={16} /></button>
                </div>
              </label>
              {detect && <div className={`alert ${detect.ok ? 'success' : 'error'}`}>{detect.text}</div>}

              <h4>{t('Authentification PAM')}</h4>
              <div className="field">
                <span>{t('Mode de connexion')}</span>
                <div className="segmented">
                  <button className={s.rdpMode === 'password' ? 'on' : ''} onClick={() => set('rdpMode', 'password')}>{t('Mot de passe MFA caching')}</button>
                  <button className={s.rdpMode === 'rdpfile' ? 'on' : ''} onClick={() => set('rdpMode', 'rdpfile')}>{t('Fichier RDP généré par le PAM')}</button>
                </div>
              </div>
              {s.rdpMode === 'password' ? (
                <div className="form-grid">
                  <label className="field span2">
                    <span>{t('Passerelle RDP PAM')}</span>
                    <input className="mono" value={s.rdpGatewayHost} onChange={(e) => set('rdpGatewayHost', e.target.value)} spellCheck={false} />
                  </label>
                  <p className="hint span2">
                    {markup(
                      t("Nom d'utilisateur généré : {format}, mot de passe : jeton MFA caching. La passerelle est authentifiée avec ses identifiants documentés."),
                      { format: <code>{t('secureaccess /i <vous> /s <tenant> /a <cible> [/u compte /d domaine /n réseau /v id] /m')}</code> },
                    )}
                  </p>
                  <label className="check span2">
                    <input type="checkbox" checked={s.rdpElevated} onChange={(e) => set('rdpElevated', e.target.checked)} />
                    {t('Élévation juste-à-temps (/e, comptes vaultés)')}
                  </label>
                </div>
              ) : (
                <label className="check">
                  <input type="checkbox" checked={s.rdpElevated} onChange={(e) => set('rdpElevated', e.target.checked)} />
                  {t('Demander des privilèges élevés (ZSP)')}
                </label>
              )}

              <h4>{t('Codec graphique')}</h4>
              <div className="segmented">
                <button className={s.rdpCodec !== 'h264' ? 'on' : ''} onClick={() => set('rdpCodec', 'rfx')}>{t('RemoteFX progressif (recommandé)')}</button>
                <button className={s.rdpCodec === 'h264' ? 'on' : ''} onClick={() => set('rdpCodec', 'h264')}>H.264 / AVC444</button>
              </div>
              <p className="hint">
                {t('Pipeline graphique RemoteFX sans H.264, effets visuels de la détection automatique, TLS 1.2. H.264 réduit la bande passante mais charge davantage le proxy PAM et le décodage.')}
              </p>
              <label className="check">
                <input type="checkbox" checked={s.rdpLightProfile} onChange={(e) => set('rdpLightProfile', e.target.checked)} />{' '}
                {t('Profil allégé (sans glissement de fenêtre plein contenu, animations ni composition) pour les liaisons lentes')}
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpNla} onChange={(e) => set('rdpNla', e.target.checked)} /> {t('Authentification NLA (CredSSP) — désactivée pour la passerelle PAM')}
              </label>
              <div className="field">
                <span>{t('Résolution de la session intégrée')}</span>
                <div className="segmented">
                  {(['auto', 'hidpi', 'logical'] as const).map((m) => (
                    <button
                      key={m}
                      className={resolutionMode(s) === m ? 'on' : ''}
                      onClick={() => setS({ ...s, rdpResolution: m, rdpNoHiDpi: false })}
                    >
                      {m === 'auto' ? t('Automatique') : m === 'hidpi' ? t('HiDPI (nette)') : t('Logique (fluide)')}
                    </button>
                  ))}
                </div>
              </div>
              <p className="hint">
                {t('Automatique : pixels physiques (net sur écran HiDPI), sauf si le serveur n’utilise pas l’accélération graphique ; la session passe alors en résolution logique, quatre fois moins de pixels à encoder pour le serveur, donc bien plus fluide.')}
              </p>

              <h4>{t('Clavier')}</h4>
              <div className="field">
                <span>{t('Saisie')}</span>
                <div className="segmented">
                  <button className={s.rdpKeyboard !== 'unicode' ? 'on' : ''} onClick={() => set('rdpKeyboard', 'scancode')}>{t('Touches physiques')}</button>
                  <button className={s.rdpKeyboard === 'unicode' ? 'on' : ''} onClick={() => set('rdpKeyboard', 'unicode')}>{t('Caractères')}</button>
                </div>
              </div>
              <p className="hint">
                {t('Touches physiques : la disposition clavier de la session distante s’applique. Caractères : chaque caractère tapé avec la disposition de ce poste est converti en touches de la disposition du serveur (ci-dessous, modifiable par session dans la barre d’outils) ; les raccourcis restent des touches.')}
              </p>
              <label className="field">
                <span>{t('Disposition clavier du serveur')}</span>
                <select value={s.rdpKeyboardLayout || ''} onChange={(e) => set('rdpKeyboardLayout', e.target.value)}>
                  <option value="">
                    {kbd.detected ? t('Celle de ce poste ({name})', { name: layoutName(kbd.detected) }) : t('Celle de ce poste (non détectée)')}
                  </option>
                  <option value="none">{t('Aucune (disposition par défaut du serveur)')}</option>
                  {kbd.layouts.map((l) => (
                    <option key={l.id} value={`0x${l.id.toString(16).toUpperCase().padStart(8, '0')}`}>{l.name}</option>
                  ))}
                </select>
              </label>
              <p className="hint">{t('Annoncée à Windows, qui l’applique à l’ouverture de la session si elle est installée sur le serveur ; utilisée aussi par le mode caractères.')}</p>

              <h4>{t('Lecteurs et fichiers')}</h4>
              <label className="check">
                <input type="checkbox" checked={s.rdpDropFolder} onChange={(e) => set('rdpDropFolder', e.target.checked)} />{' '}
                {markup(
                  t("Dossier d'échange : les fichiers glissés sur une session y sont copiés, visible dans Windows sous {path}"),
                  { path: <code>\\tsclient\Transferts</code> },
                )}
              </label>
              {s.rdpDropFolder && (
                <div className="drive-row">
                  <input value={s.rdpDropDir} onChange={(e) => set('rdpDropDir', e.target.value)} placeholder={t('~/PAM Transferts (par défaut)')} spellCheck={false} />
                  <button className="btn small" onClick={async () => { const p = await api.browseFolder(t("Dossier d'échange")); if (p) set('rdpDropDir', p); }}>
                    <FolderOpen size={14} /> {t('Parcourir')}
                  </button>
                </div>
              )}
              <p className="hint">
                {markup(t('Dossiers locaux partagés avec les sessions (accessibles dans Windows sous {path}) :'), {
                  path: <code>\\tsclient\&lt;{t('nom')}&gt;</code>,
                })}
              </p>
              {(s.rdpDrives || []).map((d, i) => (
                <div className="drive-row" key={i}>
                  <input className="drive-name" value={d.name} placeholder={t('Nom')} onChange={(e) => set('rdpDrives', (s.rdpDrives || []).map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))} spellCheck={false} />
                  <input value={d.path} placeholder={t('Chemin du dossier')} onChange={(e) => set('rdpDrives', (s.rdpDrives || []).map((x, j) => (j === i ? { ...x, path: e.target.value } : x)))} spellCheck={false} />
                  <button className="icon-btn small" title={t('Retirer')} onClick={() => set('rdpDrives', (s.rdpDrives || []).filter((_, j) => j !== i))}>
                    <X size={14} />
                  </button>
                </div>
              ))}
              <button
                className="btn small"
                onClick={async () => {
                  const p = await api.browseFolder(t('Dossier à partager avec les sessions RDP'));
                  if (!p) return;
                  const name = p.split(/[\\/]/).filter(Boolean).pop() || t('Dossier');
                  set('rdpDrives', [...(s.rdpDrives || []), { name, path: p }]);
                }}
              >
                <FolderPlus size={14} /> {t('Ajouter un dossier partagé')}
              </button>

              <h4>{t('Affichage')}</h4>
              <label className="check">
                <input type="checkbox" checked={s.rdpFullscreen} onChange={(e) => set('rdpFullscreen', e.target.checked)} /> {t('Plein écran')}
              </label>
              {!s.rdpFullscreen && (
                <div className="form-grid">
                  <label className="field">
                    <span>{t('Largeur')}</span>
                    <input type="number" value={s.rdpWidth} onChange={(e) => set('rdpWidth', parseInt(e.target.value) || 0)} />
                  </label>
                  <label className="field">
                    <span>{t('Hauteur')}</span>
                    <input type="number" value={s.rdpHeight} onChange={(e) => set('rdpHeight', parseInt(e.target.value) || 0)} />
                  </label>
                </div>
              )}
              <label className="check">
                <input type="checkbox" checked={s.rdpDynamicResolution} onChange={(e) => set('rdpDynamicResolution', e.target.checked)} /> {t('Résolution dynamique')}
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpClipboard} onChange={(e) => set('rdpClipboard', e.target.checked)} /> {t('Presse-papiers partagé')}
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpIgnoreCert} onChange={(e) => set('rdpIgnoreCert', e.target.checked)} /> {t('Ignorer les erreurs de certificat (déconseillé)')}
              </label>
              <label className="field">
                <span>{t('Arguments FreeRDP supplémentaires')}</span>
                <input className="mono" value={s.freerdpExtraArgs} onChange={(e) => set('freerdpExtraArgs', e.target.value)} placeholder="/sound /microphone /drive:home,/Users/moi" spellCheck={false} />
              </label>
            </>
          )}

          {tab === 'db' && (
            <>
              <h4>PostgreSQL</h4>
              <div className="form-grid">
                <label className="field">
                  <span>{t('Base ouverte par défaut')}</span>
                  <input value={s.dbDefaultDatabase} onChange={(e) => set('dbDefaultDatabase', e.target.value)} placeholder="postgres" spellCheck={false} />
                </label>
                <label className="field">
                  <span>{t('Lignes conservées par résultat')}</span>
                  <input type="number" min={10} value={s.dbMaxRows} onChange={(e) => set('dbMaxRows', parseInt(e.target.value) || 500)} />
                </label>
              </div>
              <div className="field">
                <span>{t('Chiffrement de la connexion au proxy')}</span>
                <div className="segmented">
                  <button className={s.dbSslMode !== 'require' ? 'on' : ''} onClick={() => set('dbSslMode', 'verify-full')}>{t('TLS vérifié')}</button>
                  <button className={s.dbSslMode === 'require' ? 'on' : ''} onClick={() => set('dbSslMode', 'require')}>{t('TLS sans vérification')}</button>
                </div>
              </div>
              <p className="hint">{t('Le proxy de base de données PAM présente un certificat public, vérifié avec les autorités du système. « Sans vérification » ne sert qu’en cas de proxy à certificat privé.')}</p>
              <h4>{t('Ligne de commande')}</h4>
              <label className="field">
                <span>{t('Client psql')}</span>
                <input className="mono" value={s.psqlPath} onChange={(e) => set('psqlPath', e.target.value)} placeholder="psql" spellCheck={false} />
              </label>
              <p className="hint">{t('psql 16 ou plus récent pour le TLS vérifié (macOS : brew install libpq). Le jeton est transmis par la variable PGPASSWORD, jamais sur la ligne de commande.')}</p>
            </>
          )}

          {tab === 'ssh' && (
            <>
              <h4>{t('Ouverture des sessions SSH')}</h4>
              <div className="segmented">
                <button className={s.sshMode === 'embedded' ? 'on' : ''} onClick={() => set('sshMode', 'embedded')}>{t('Onglet intégré')}</button>
                <button className={s.sshMode === 'external' ? 'on' : ''} onClick={() => set('sshMode', 'external')}>{t('Terminal externe (OpenSSH)')}</button>
              </div>
              {s.sshMode === 'embedded' ? (
                <>
                <div className="field">
                  <span>{t('Moteur SSH des onglets')}</span>
                  <div className="segmented">
                    <button className={s.sshEngine !== 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'openssh')}>{t('OpenSSH du système (recommandé)')}</button>
                    <button className={s.sshEngine === 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'native')}>{t('Natif (Go)')}</button>
                  </div>
                </div>
                {s.sshEngine !== 'native' && (
                  <label className="field">
                    <span>{t('Exécutable ssh')}</span>
                    <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
                  </label>
                )}
                <div className="form-grid">
                  <label className="field">
                    <span>{t('Taille de police')}</span>
                    <input type="number" min={8} max={32} value={s.terminalFontSize} onChange={(e) => set('terminalFontSize', parseInt(e.target.value) || 14)} />
                  </label>
                  <label className="field">
                    <span>{t('Police')}</span>
                    <input value={s.terminalFont} onChange={(e) => set('terminalFont', e.target.value)} />
                  </label>
                </div>
                </>
              ) : (
                <>
                  <label className="field">
                    <span>{t('Exécutable ssh')}</span>
                    <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
                  </label>
                  <label className="field">
                    <span>{t('Commande de terminal personnalisée (vide = terminal du système)')}</span>
                    <input className="mono" value={s.sshTerminal} onChange={(e) => set('sshTerminal', e.target.value)} placeholder="wezterm start -- {ssh}" spellCheck={false} />
                  </label>
                  <p className="hint">
                    {markup(t('{ssh} est remplacé par la commande ssh complète, {title} par le nom de la connexion.'), {
                      ssh: <code>{'{ssh}'}</code>,
                      title: <code>{'{title}'}</code>,
                    })}
                  </p>
                </>
              )}
            </>
          )}

          {tab === 'about' && (
            <div className="about">
              <h3>PAM Desktop Manager <span className="muted">{version}</span></h3>
              <p>{t("Gestionnaire de connexions RDP et SSH s'appuyant sur la passerelle PAM.")}</p>
              <ul>
                <li>{t('Authentification MFA (IdP fédéré possible)')}</li>
                <li>{t('Inventaire des machines via le portail PAM')}</li>
                <li>{t('Mot de passe et clé SSH MFA caching fournis par le PAM')}</li>
                <li>{t('Bureau à distance via FreeRDP, terminal via xterm.js')}</li>
              </ul>
              <p className="muted">{t('Basé sur Wails et FreeRDP.')}</p>
            </div>
          )}
        </div>
      </div>
    </Modal>
  );
}
