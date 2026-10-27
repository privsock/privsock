export namespace files {
	
	export class Entry {
	    name: string;
	    path: string;
	    dir: boolean;
	    link: boolean;
	    size: number;
	    mode: string;
	    modTime: number;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.dir = source["dir"];
	        this.link = source["link"];
	        this.size = source["size"];
	        this.mode = source["mode"];
	        this.modTime = source["modTime"];
	    }
	}

}

export namespace launch {
	
	export class KeyboardLayout {
	    id: number;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new KeyboardLayout(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}
	export class Session {
	    id: string;
	    connectionId: string;
	    name: string;
	    protocol: string;
	    target: string;
	    // Go type: time
	    startedAt: any;
	    pid: number;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.connectionId = source["connectionId"];
	        this.name = source["name"];
	        this.protocol = source["protocol"];
	        this.target = source["target"];
	        this.startedAt = this.convertValues(source["startedAt"], null);
	        this.pid = source["pid"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class AppState {
	    loggedIn: boolean;
	    username: string;
	    subdomain: string;
	    platformDomain: string;
	    expiresAt: string;
	    version: string;
	    os: string;
	    freerdp: string;
	    rdpEmbedded: boolean;
	    benchUrl?: string;
	    language: string;
	    freerdpError: string;
	
	    static createFrom(source: any = {}) {
	        return new AppState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.loggedIn = source["loggedIn"];
	        this.username = source["username"];
	        this.subdomain = source["subdomain"];
	        this.platformDomain = source["platformDomain"];
	        this.expiresAt = source["expiresAt"];
	        this.version = source["version"];
	        this.os = source["os"];
	        this.freerdp = source["freerdp"];
	        this.rdpEmbedded = source["rdpEmbedded"];
	        this.benchUrl = source["benchUrl"];
	        this.language = source["language"];
	        this.freerdpError = source["freerdpError"];
	    }
	}
	export class ConnectResult {
	    action: string;
	    url: string;
	    sessionId: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.action = source["action"];
	        this.url = source["url"];
	        this.sessionId = source["sessionId"];
	        this.name = source["name"];
	    }
	}
	export class Connection {
	    id: string;
	    source: string;
	    name: string;
	    protocol: string;
	    address: string;
	    port: number;
	    targetUser: string;
	    domain: string;
	    networkName: string;
	    accessMethod: string;
	    platformId: string;
	    platformType: string;
	    osType: string;
	    folder: string;
	    description: string;
	    favorite: boolean;
	    lastUsed: string;
	
	    static createFrom(source: any = {}) {
	        return new Connection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.source = source["source"];
	        this.name = source["name"];
	        this.protocol = source["protocol"];
	        this.address = source["address"];
	        this.port = source["port"];
	        this.targetUser = source["targetUser"];
	        this.domain = source["domain"];
	        this.networkName = source["networkName"];
	        this.accessMethod = source["accessMethod"];
	        this.platformId = source["platformId"];
	        this.platformType = source["platformType"];
	        this.osType = source["osType"];
	        this.folder = source["folder"];
	        this.description = source["description"];
	        this.favorite = source["favorite"];
	        this.lastUsed = source["lastUsed"];
	    }
	}
	export class ConnectionInfo {
	    protocol: string;
	    gateway: string;
	    host: string;
	    port: number;
	    username: string;
	    command: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.protocol = source["protocol"];
	        this.gateway = source["gateway"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.username = source["username"];
	        this.command = source["command"];
	    }
	}
	export class DropResult {
	    count: number;
	    dir: string;
	    share: string;
	
	    static createFrom(source: any = {}) {
	        return new DropResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.count = source["count"];
	        this.dir = source["dir"];
	        this.share = source["share"];
	    }
	}
	export class KeyboardInfo {
	    layouts: launch.KeyboardLayout[];
	    detected: number;
	
	    static createFrom(source: any = {}) {
	        return new KeyboardInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.layouts = this.convertValues(source["layouts"], launch.KeyboardLayout);
	        this.detected = source["detected"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Listing {
	    path: string;
	    parent: string;
	    entries: files.Entry[];
	
	    static createFrom(source: any = {}) {
	        return new Listing(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.parent = source["parent"];
	        this.entries = this.convertValues(source["entries"], files.Entry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPInfo {
	    localHome: string;
	    remoteHome: string;
	
	    static createFrom(source: any = {}) {
	        return new SFTPInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.localHome = source["localHome"];
	        this.remoteHome = source["remoteHome"];
	    }
	}
	export class Transfer {
	    id: string;
	    tabId: string;
	    direction: string;
	    label: string;
	    destDir: string;
	    done: number;
	    total: number;
	    current: string;
	    state: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new Transfer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.tabId = source["tabId"];
	        this.direction = source["direction"];
	        this.label = source["label"];
	        this.destDir = source["destDir"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.current = source["current"];
	        this.state = source["state"];
	        this.error = source["error"];
	    }
	}
	export class ViewerInfo {
	    sessionId: string;
	    url: string;
	    title: string;
	    width: number;
	    height: number;
	
	    static createFrom(source: any = {}) {
	        return new ViewerInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.url = source["url"];
	        this.title = source["title"];
	        this.width = source["width"];
	        this.height = source["height"];
	    }
	}

}

export namespace pam {
	
	export class Mechanism {
	    id: string;
	    name: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new Mechanism(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.label = source["label"];
	    }
	}
	export class Step {
	    kind: string;
	    prompt?: string;
	    message?: string;
	    mechanisms?: Mechanism[];
	    mechanism?: Mechanism;
	    generatedValue?: string;
	    canAnswer?: boolean;
	    url?: string;
	
	    static createFrom(source: any = {}) {
	        return new Step(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.prompt = source["prompt"];
	        this.message = source["message"];
	        this.mechanisms = this.convertValues(source["mechanisms"], Mechanism);
	        this.mechanism = this.convertValues(source["mechanism"], Mechanism);
	        this.generatedValue = source["generatedValue"];
	        this.canAnswer = source["canAnswer"];
	        this.url = source["url"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace store {
	
	export class Drive {
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new Drive(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class Entry {
	    id: string;
	    name: string;
	    folder: string;
	    protocol: string;
	    address: string;
	    port: number;
	    targetUser: string;
	    domain: string;
	    networkName: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.folder = source["folder"];
	        this.protocol = source["protocol"];
	        this.address = source["address"];
	        this.port = source["port"];
	        this.targetUser = source["targetUser"];
	        this.domain = source["domain"];
	        this.networkName = source["networkName"];
	        this.description = source["description"];
	    }
	}
	export class Settings {
	    lastUsername: string;
	    tenantSubdomain: string;
	    identityUrl: string;
	    rdpMode: string;
	    rdpClient: string;
	    freerdpPath: string;
	    freerdpExtraArgs: string;
	    rdpGatewayHost: string;
	    rdpFullscreen: boolean;
	    rdpWidth: number;
	    rdpHeight: number;
	    rdpDynamicResolution: boolean;
	    rdpClipboard: boolean;
	    rdpIgnoreCert: boolean;
	    rdpElevated: boolean;
	    rdpCodec: string;
	    rdpNla: boolean;
	    rdpLightProfile: boolean;
	    rdpDropFolder: boolean;
	    rdpDropDir: string;
	    rdpDrives: Drive[];
	    rdpKeyboard: string;
	    rdpKeyboardLayout: string;
	    rdpResolution: string;
	    rdpNoHiDpi: boolean;
	    sshMode: string;
	    sshEngine: string;
	    sshPath: string;
	    sshTerminal: string;
	    terminalFontSize: number;
	    terminalFont: string;
	    diagnostics: boolean;
	    language: string;
	    theme: string;
	    groupBy: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lastUsername = source["lastUsername"];
	        this.tenantSubdomain = source["tenantSubdomain"];
	        this.identityUrl = source["identityUrl"];
	        this.rdpMode = source["rdpMode"];
	        this.rdpClient = source["rdpClient"];
	        this.freerdpPath = source["freerdpPath"];
	        this.freerdpExtraArgs = source["freerdpExtraArgs"];
	        this.rdpGatewayHost = source["rdpGatewayHost"];
	        this.rdpFullscreen = source["rdpFullscreen"];
	        this.rdpWidth = source["rdpWidth"];
	        this.rdpHeight = source["rdpHeight"];
	        this.rdpDynamicResolution = source["rdpDynamicResolution"];
	        this.rdpClipboard = source["rdpClipboard"];
	        this.rdpIgnoreCert = source["rdpIgnoreCert"];
	        this.rdpElevated = source["rdpElevated"];
	        this.rdpCodec = source["rdpCodec"];
	        this.rdpNla = source["rdpNla"];
	        this.rdpLightProfile = source["rdpLightProfile"];
	        this.rdpDropFolder = source["rdpDropFolder"];
	        this.rdpDropDir = source["rdpDropDir"];
	        this.rdpDrives = this.convertValues(source["rdpDrives"], Drive);
	        this.rdpKeyboard = source["rdpKeyboard"];
	        this.rdpKeyboardLayout = source["rdpKeyboardLayout"];
	        this.rdpResolution = source["rdpResolution"];
	        this.rdpNoHiDpi = source["rdpNoHiDpi"];
	        this.sshMode = source["sshMode"];
	        this.sshEngine = source["sshEngine"];
	        this.sshPath = source["sshPath"];
	        this.sshTerminal = source["sshTerminal"];
	        this.terminalFontSize = source["terminalFontSize"];
	        this.terminalFont = source["terminalFont"];
	        this.diagnostics = source["diagnostics"];
	        this.language = source["language"];
	        this.theme = source["theme"];
	        this.groupBy = source["groupBy"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

