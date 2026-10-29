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
	    dbDev?: boolean;
	    dbDevAutopilot?: boolean;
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
	        this.dbDev = source["dbDev"];
	        this.dbDevAutopilot = source["dbDevAutopilot"];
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

export namespace pg {
	
	export class Column {
	    name: string;
	    type: string;
	    nullable: boolean;
	    default: string;
	    identity: string;
	    generated: boolean;
	    comment: string;
	    position: number;
	
	    static createFrom(source: any = {}) {
	        return new Column(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.nullable = source["nullable"];
	        this.default = source["default"];
	        this.identity = source["identity"];
	        this.generated = source["generated"];
	        this.comment = source["comment"];
	        this.position = source["position"];
	    }
	}
	export class ColumnDef {
	    name: string;
	    type: string;
	    nullable: boolean;
	    default: string;
	    primaryKey: boolean;
	    unique: boolean;
	    comment: string;
	
	    static createFrom(source: any = {}) {
	        return new ColumnDef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.nullable = source["nullable"];
	        this.default = source["default"];
	        this.primaryKey = source["primaryKey"];
	        this.unique = source["unique"];
	        this.comment = source["comment"];
	    }
	}
	export class Completion {
	    schemas: string[];
	    tables: Record<string, Array<string>>;
	
	    static createFrom(source: any = {}) {
	        return new Completion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.schemas = source["schemas"];
	        this.tables = source["tables"];
	    }
	}
	export class Constraint {
	    name: string;
	    kind: string;
	    columns: string[];
	    definition: string;
	    refSchema: string;
	    refTable: string;
	    refColumns: string[];
	
	    static createFrom(source: any = {}) {
	        return new Constraint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.columns = source["columns"];
	        this.definition = source["definition"];
	        this.refSchema = source["refSchema"];
	        this.refTable = source["refTable"];
	        this.refColumns = source["refColumns"];
	    }
	}
	export class DataRequest {
	    where: string;
	    orderBy: string;
	    limit: number;
	    offset: number;
	
	    static createFrom(source: any = {}) {
	        return new DataRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.where = source["where"];
	        this.orderBy = source["orderBy"];
	        this.limit = source["limit"];
	        this.offset = source["offset"];
	    }
	}
	export class Database {
	    name: string;
	    owner: string;
	    encoding: string;
	    collation: string;
	    sizeBytes: number;
	    comment: string;
	    allowConn: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Database(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.owner = source["owner"];
	        this.encoding = source["encoding"];
	        this.collation = source["collation"];
	        this.sizeBytes = source["sizeBytes"];
	        this.comment = source["comment"];
	        this.allowConn = source["allowConn"];
	    }
	}
	export class Index {
	    name: string;
	    columns: string[];
	    unique: boolean;
	    primary: boolean;
	    method: string;
	    definition: string;
	
	    static createFrom(source: any = {}) {
	        return new Index(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.columns = source["columns"];
	        this.unique = source["unique"];
	        this.primary = source["primary"];
	        this.method = source["method"];
	        this.definition = source["definition"];
	    }
	}
	export class RoleDef {
	    name: string;
	    login: boolean;
	    superuser: boolean;
	    createDb: boolean;
	    createRole: boolean;
	    inherit: boolean;
	    replication: boolean;
	    bypassRls: boolean;
	    connLimit: number;
	    validUntil: string;
	    password: string;
	    memberOf: string[];
	    comment: string;
	
	    static createFrom(source: any = {}) {
	        return new RoleDef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.login = source["login"];
	        this.superuser = source["superuser"];
	        this.createDb = source["createDb"];
	        this.createRole = source["createRole"];
	        this.inherit = source["inherit"];
	        this.replication = source["replication"];
	        this.bypassRls = source["bypassRls"];
	        this.connLimit = source["connLimit"];
	        this.validUntil = source["validUntil"];
	        this.password = source["password"];
	        this.memberOf = source["memberOf"];
	        this.comment = source["comment"];
	    }
	}
	export class Operation {
	    kind: string;
	    database: string;
	    schema: string;
	    name: string;
	    newName: string;
	    cascade: boolean;
	    force: boolean;
	    owner: string;
	    template: string;
	    encoding: string;
	    comment: string;
	    target: string;
	    columns: ColumnDef[];
	    column: string;
	    unique: boolean;
	    method: string;
	    indexColumns: string[];
	    role?: RoleDef;
	
	    static createFrom(source: any = {}) {
	        return new Operation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.database = source["database"];
	        this.schema = source["schema"];
	        this.name = source["name"];
	        this.newName = source["newName"];
	        this.cascade = source["cascade"];
	        this.force = source["force"];
	        this.owner = source["owner"];
	        this.template = source["template"];
	        this.encoding = source["encoding"];
	        this.comment = source["comment"];
	        this.target = source["target"];
	        this.columns = this.convertValues(source["columns"], ColumnDef);
	        this.column = source["column"];
	        this.unique = source["unique"];
	        this.method = source["method"];
	        this.indexColumns = source["indexColumns"];
	        this.role = this.convertValues(source["role"], RoleDef);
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
	export class QueryError {
	    message: string;
	    detail: string;
	    hint: string;
	    code: string;
	    position: number;
	
	    static createFrom(source: any = {}) {
	        return new QueryError(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.message = source["message"];
	        this.detail = source["detail"];
	        this.hint = source["hint"];
	        this.code = source["code"];
	        this.position = source["position"];
	    }
	}
	export class ResultColumn {
	    name: string;
	    type: string;
	    numeric: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ResultColumn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.numeric = source["numeric"];
	    }
	}
	export class ResultSet {
	    command: string;
	    columns: ResultColumn[];
	    rows: string[][];
	    rowsAffected: number;
	    truncated: boolean;
	    durationMs: number;
	
	    static createFrom(source: any = {}) {
	        return new ResultSet(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.command = source["command"];
	        this.columns = this.convertValues(source["columns"], ResultColumn);
	        this.rows = source["rows"];
	        this.rowsAffected = source["rowsAffected"];
	        this.truncated = source["truncated"];
	        this.durationMs = source["durationMs"];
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
	export class QueryResult {
	    sets: ResultSet[];
	    notices: string[];
	    txStatus: string;
	    error?: QueryError;
	
	    static createFrom(source: any = {}) {
	        return new QueryResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sets = this.convertValues(source["sets"], ResultSet);
	        this.notices = source["notices"];
	        this.txStatus = source["txStatus"];
	        this.error = this.convertValues(source["error"], QueryError);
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
	export class Relation {
	    name: string;
	    kind: string;
	    owner: string;
	    comment: string;
	    rowEstimate: number;
	    sizeBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new Relation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.owner = source["owner"];
	        this.comment = source["comment"];
	        this.rowEstimate = source["rowEstimate"];
	        this.sizeBytes = source["sizeBytes"];
	    }
	}
	
	
	export class Role {
	    name: string;
	    superuser: boolean;
	    createDb: boolean;
	    createRole: boolean;
	    inherit: boolean;
	    login: boolean;
	    replication: boolean;
	    bypassRls: boolean;
	    connLimit: number;
	    validUntil: string;
	    memberOf: string[];
	    members: string[];
	    comment: string;
	    system: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Role(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.superuser = source["superuser"];
	        this.createDb = source["createDb"];
	        this.createRole = source["createRole"];
	        this.inherit = source["inherit"];
	        this.login = source["login"];
	        this.replication = source["replication"];
	        this.bypassRls = source["bypassRls"];
	        this.connLimit = source["connLimit"];
	        this.validUntil = source["validUntil"];
	        this.memberOf = source["memberOf"];
	        this.members = source["members"];
	        this.comment = source["comment"];
	        this.system = source["system"];
	    }
	}
	
	export class Routine {
	    name: string;
	    kind: string;
	    arguments: string;
	    returns: string;
	    language: string;
	    owner: string;
	    comment: string;
	
	    static createFrom(source: any = {}) {
	        return new Routine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.arguments = source["arguments"];
	        this.returns = source["returns"];
	        this.language = source["language"];
	        this.owner = source["owner"];
	        this.comment = source["comment"];
	    }
	}
	export class RowChange {
	    kind: string;
	    key: Record<string, any>;
	    values: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new RowChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.key = source["key"];
	        this.values = source["values"];
	    }
	}
	export class Schema {
	    name: string;
	    owner: string;
	    comment: string;
	    system: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Schema(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.owner = source["owner"];
	        this.comment = source["comment"];
	        this.system = source["system"];
	    }
	}
	export class SchemaObjects {
	    relations: Relation[];
	    routines: Routine[];
	    types: string[];
	
	    static createFrom(source: any = {}) {
	        return new SchemaObjects(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.relations = this.convertValues(source["relations"], Relation);
	        this.routines = this.convertValues(source["routines"], Routine);
	        this.types = source["types"];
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
	export class ServerInfo {
	    version: string;
	    currentUser: string;
	    defaultDatabase: string;
	    superuser: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ServerInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.currentUser = source["currentUser"];
	        this.defaultDatabase = source["defaultDatabase"];
	        this.superuser = source["superuser"];
	    }
	}
	export class TableData {
	    result: ResultSet;
	    keyColumns: string[];
	    hiddenCtid: boolean;
	    editable: boolean;
	    total: number;
	    sql: string;
	
	    static createFrom(source: any = {}) {
	        return new TableData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.result = this.convertValues(source["result"], ResultSet);
	        this.keyColumns = source["keyColumns"];
	        this.hiddenCtid = source["hiddenCtid"];
	        this.editable = source["editable"];
	        this.total = source["total"];
	        this.sql = source["sql"];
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
	export class Trigger {
	    name: string;
	    definition: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Trigger(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.definition = source["definition"];
	        this.enabled = source["enabled"];
	    }
	}
	export class TableDetails {
	    schema: string;
	    name: string;
	    kind: string;
	    columns: Column[];
	    constraints: Constraint[];
	    indexes: Index[];
	    triggers: Trigger[];
	    primaryKey: string[];
	    comment: string;
	
	    static createFrom(source: any = {}) {
	        return new TableDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.schema = source["schema"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.columns = this.convertValues(source["columns"], Column);
	        this.constraints = this.convertValues(source["constraints"], Constraint);
	        this.indexes = this.convertValues(source["indexes"], Index);
	        this.triggers = this.convertValues(source["triggers"], Trigger);
	        this.primaryKey = source["primaryKey"];
	        this.comment = source["comment"];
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
	export class TerminalTheme {
	    id: string;
	    name: string;
	    base: string;
	    colors: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new TerminalTheme(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.base = source["base"];
	        this.colors = source["colors"];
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
	    terminalTheme: string;
	    terminalThemes: TerminalTheme[];
	    dbDefaultDatabase: string;
	    dbSslMode: string;
	    dbMaxRows: number;
	    psqlPath: string;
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
	        this.terminalTheme = source["terminalTheme"];
	        this.terminalThemes = this.convertValues(source["terminalThemes"], TerminalTheme);
	        this.dbDefaultDatabase = source["dbDefaultDatabase"];
	        this.dbSslMode = source["dbSslMode"];
	        this.dbMaxRows = source["dbMaxRows"];
	        this.psqlPath = source["psqlPath"];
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

