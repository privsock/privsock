// Fictional database of the demo ("orders" on pg-orders, same model on the
// other engines): databases, schemas, tables with columns, rows, DDL, roles
// and the answers of the SQL console.
import { now } from './scene';

type Col = { name: string; type: string; nullable?: boolean; default?: string; identity?: string; comment?: string };

const tables: Record<string, { comment: string; rows: number; size: number; cols: Col[]; fks?: [string, string, string][] }> = {
  customers: {
    comment: 'Customer accounts',
    rows: 18_420,
    size: 4_718_592,
    cols: [
      { name: 'id', type: 'bigint', identity: 'ALWAYS' },
      { name: 'name', type: 'text' },
      { name: 'email', type: 'text' },
      { name: 'country', type: 'char(2)' },
      { name: 'segment', type: 'text', default: "'standard'::text" },
      { name: 'is_active', type: 'boolean', default: 'true' },
      { name: 'created_at', type: 'timestamp with time zone', default: 'now()' },
    ],
  },
  orders: {
    comment: 'Customer orders',
    rows: 1_284_311,
    size: 241_172_480,
    cols: [
      { name: 'id', type: 'bigint', identity: 'ALWAYS' },
      { name: 'reference', type: 'text', comment: 'Human-readable order number' },
      { name: 'customer_id', type: 'bigint' },
      { name: 'status', type: 'sales.order_status', default: "'pending'::sales.order_status" },
      { name: 'total_amount', type: 'numeric(12,2)' },
      { name: 'currency', type: 'char(3)', default: "'EUR'::bpchar" },
      { name: 'created_at', type: 'timestamp with time zone', default: 'now()' },
      { name: 'shipped_at', type: 'timestamp with time zone', nullable: true },
    ],
    fks: [['orders_customer_id_fkey', 'customer_id', 'customers']],
  },
  order_items: {
    comment: 'Lines of the orders',
    rows: 4_902_118,
    size: 512_753_664,
    cols: [
      { name: 'order_id', type: 'bigint' },
      { name: 'line_no', type: 'integer' },
      { name: 'product_id', type: 'bigint' },
      { name: 'quantity', type: 'integer' },
      { name: 'unit_price', type: 'numeric(10,2)' },
    ],
    fks: [
      ['order_items_order_id_fkey', 'order_id', 'orders'],
      ['order_items_product_id_fkey', 'product_id', 'products'],
    ],
  },
  products: {
    comment: 'Catalogue',
    rows: 2_310,
    size: 868_352,
    cols: [
      { name: 'id', type: 'bigint', identity: 'ALWAYS' },
      { name: 'sku', type: 'text' },
      { name: 'label', type: 'text' },
      { name: 'unit_price', type: 'numeric(10,2)' },
      { name: 'stock', type: 'integer', default: '0' },
    ],
  },
  invoices: {
    comment: 'Issued invoices',
    rows: 1_190_004,
    size: 182_452_224,
    cols: [
      { name: 'id', type: 'bigint', identity: 'ALWAYS' },
      { name: 'order_id', type: 'bigint' },
      { name: 'number', type: 'text' },
      { name: 'issued_on', type: 'date' },
      { name: 'paid', type: 'boolean', default: 'false' },
    ],
    fks: [['invoices_order_id_fkey', 'order_id', 'orders']],
  },
  shipments: {
    comment: 'Parcels and carriers',
    rows: 1_101_877,
    size: 150_994_944,
    cols: [
      { name: 'id', type: 'bigint', identity: 'ALWAYS' },
      { name: 'order_id', type: 'bigint' },
      { name: 'carrier', type: 'text' },
      { name: 'tracking_no', type: 'text', nullable: true },
      { name: 'delivered_at', type: 'timestamp with time zone', nullable: true },
    ],
    fks: [['shipments_order_id_fkey', 'order_id', 'orders']],
  },
};

const companies = [
  'Atlas Freight', 'Bluefin Outdoor', 'Copperleaf Studio', 'Driftwood Bakery', 'Elmstead Clinic', 'Fernhill Books', 'Granite Peak Supply',
  'Harbor Lane Foods', 'Ironbark Tools', 'Juniper Health', 'Kestrel Labs', 'Lumen Optics', 'Maple & Stone', 'Northgate Motors',
  'Orchid Retail', 'Pinecrest Hotels', 'Quarry Coffee', 'Redwood Analytics', 'Saltmarsh Seafood', 'Tidewater Marine', 'Upland Farms',
  'Vantage Print', 'Willowbrook School', 'Yarrow Pharmacy', 'Zephyr Cycles', 'Amberline Media', 'Brightwater Spa', 'Cobalt Robotics',
  'Dunmore Textiles', 'Evergreen Nursery', 'Foxglove Florist', 'Gullwing Air',
];
const countries = ['FR', 'DE', 'BE', 'ES', 'IT', 'NL', 'CH', 'GB', 'PT', 'IE'];
const segments = ['enterprise', 'standard', 'standard', 'smb', 'public'];
const statuses = ['delivered', 'shipped', 'paid', 'delivered', 'shipped', 'delivered', 'paid', 'delivered', 'shipped', 'cancelled'];

// Deterministic pseudo-random numbers: the same data in every capture.
let seed = 42;
const rnd = () => ((seed = (seed * 16807) % 2147483647) / 2147483647);
const pad = (n: number, w = 2) => String(n).padStart(w, '0');
const ts = (d: Date) =>
  `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}+01`;

function customerRows(n: number) {
  seed = 7;
  return Array.from({ length: n }, (_, i) => {
    const name = companies[i % companies.length];
    const slug = name.toLowerCase().replace(/[^a-z]+/g, '-').replace(/-$/, '');
    return [
      String(10_240 + i * 7),
      name,
      `orders@${slug}.example`,
      countries[Math.floor(rnd() * countries.length)],
      segments[Math.floor(rnd() * segments.length)],
      rnd() > 0.12 ? 'true' : 'false',
      ts(new Date(now - (400 + i * 23) * 86_400_000 - rnd() * 86_400_000)),
    ];
  });
}

function orderRows(n: number) {
  seed = 11;
  return Array.from({ length: n }, (_, i) => {
    const created = new Date(now - (i * 3.7 + rnd() * 2) * 3600_000);
    const status = statuses[Math.floor(rnd() * statuses.length)];
    return [
      String(1_284_311 - i * 3),
      `SO-2026-${pad(48_211 - i * 3, 6)}`,
      companies[Math.floor(rnd() * companies.length)],
      i < 3 ? 'pending' : status,
      (40 + rnd() * 2400).toFixed(2),
      ts(created),
    ];
  });
}

// ------------------------------------------------------------------ explorer

export type Dialect = 'postgres' | 'mysql' | 'oracle';

export function serverInfo(dialect: Dialect, mariadb = false) {
  switch (dialect) {
    case 'mysql':
      return { dialect, version: mariadb ? '11.4.3-MariaDB' : '8.4.3', currentUser: 'app_owner@%', defaultDatabase: 'orders', superuser: false };
    case 'oracle':
      return { dialect, version: '19.24.0.0.0', currentUser: 'APP_OWNER', defaultDatabase: 'ERPPDB', superuser: false };
    default:
      return { dialect, version: '16.4', currentUser: 'app_owner', defaultDatabase: 'orders', superuser: false };
  }
}

export function databases(dialect: Dialect) {
  const db = (name: string, size: number, comment = '') => ({ name, owner: 'app_owner', encoding: 'UTF8', collation: 'en_US.UTF-8', sizeBytes: size, comment, allowConn: true });
  if (dialect === 'oracle') return [db('ERPPDB', 0)];
  return [db('orders', 1_288_490_188, 'Order management'), db('reporting', 642_252_390), db('postgres', 7_820_000)];
}

export function schemas(dialect: Dialect, database: string) {
  if (dialect === 'mysql') return [{ name: database, owner: '', comment: '', system: false }];
  if (dialect === 'oracle')
    return [
      { name: 'SALES', owner: 'SALES', comment: '', system: false },
      { name: 'HR', owner: 'HR', comment: '', system: false },
      { name: 'SYS', owner: 'SYS', comment: '', system: true },
    ];
  if (database !== 'orders') return [{ name: 'public', owner: 'app_owner', comment: 'standard public schema', system: false }];
  return [
    { name: 'sales', owner: 'app_owner', comment: 'Orders, customers, invoices', system: false },
    { name: 'audit', owner: 'app_owner', comment: 'Change history', system: false },
    { name: 'public', owner: 'pg_database_owner', comment: 'standard public schema', system: false },
    { name: 'pg_catalog', owner: 'postgres', comment: '', system: true },
    { name: 'information_schema', owner: 'postgres', comment: '', system: true },
  ];
}

export function objects(dialect: Dialect, schema: string) {
  const s = schema.toLowerCase();
  if (s === 'audit')
    return {
      relations: [
        { name: 'events', kind: 'table', owner: 'app_owner', comment: 'Row changes', rowEstimate: 9_820_331, sizeBytes: 1_610_612_736 },
        { name: 'logins', kind: 'table', owner: 'app_owner', comment: '', rowEstimate: 402_118, sizeBytes: 52_428_800 },
      ],
      routines: [],
      types: [],
    };
  if (s !== 'sales' && s !== 'orders') return { relations: [], routines: [], types: [] };
  const name = (n: string) => (dialect === 'oracle' ? n.toUpperCase() : n);
  const relations = Object.entries(tables).map(([n, t]) => ({ name: name(n), kind: 'table', owner: 'app_owner', comment: t.comment, rowEstimate: t.rows, sizeBytes: t.size }));
  relations.push({ name: name('v_daily_revenue'), kind: 'view', owner: 'app_owner', comment: 'Revenue per day and currency', rowEstimate: 0, sizeBytes: 0 });
  if (dialect === 'postgres') {
    relations.push({ name: 'mv_top_customers', kind: 'matview', owner: 'app_owner', comment: 'Refreshed nightly', rowEstimate: 500, sizeBytes: 98_304 });
    relations.push({ name: 'invoice_number_seq', kind: 'sequence', owner: 'app_owner', comment: '', rowEstimate: 0, sizeBytes: 8192 });
  }
  return {
    relations,
    routines: [
      { name: name('order_total'), kind: 'function', arguments: 'p_order_id bigint', returns: 'numeric', language: dialect === 'oracle' ? 'PL/SQL' : 'plpgsql', owner: 'app_owner', comment: 'Sum of the order lines' },
      { name: name('set_updated_at'), kind: dialect === 'postgres' ? 'function' : 'procedure', arguments: '', returns: dialect === 'postgres' ? 'trigger' : '', language: dialect === 'oracle' ? 'PL/SQL' : 'plpgsql', owner: 'app_owner', comment: '' },
    ],
    types: dialect === 'postgres' ? ['order_status'] : [],
  };
}

export function tableDetails(schema: string, table: string) {
  const t = tables[table.toLowerCase()] ?? tables.orders;
  const pk = t.cols[0].name === 'id' ? ['id'] : ['order_id', 'line_no'];
  return {
    schema,
    name: table,
    kind: 'table',
    comment: t.comment,
    columns: t.cols.map((c, i) => ({ name: c.name, type: c.type, nullable: !!c.nullable, default: c.default ?? '', identity: c.identity ?? '', generated: false, comment: c.comment ?? '', position: i + 1 })),
    primaryKey: pk,
    constraints: [
      { name: `${table}_pkey`, kind: 'primary', columns: pk, definition: `PRIMARY KEY (${pk.join(', ')})`, refSchema: '', refTable: '', refColumns: [] },
      ...(t.fks ?? []).map(([name, col, ref]) => ({ name, kind: 'foreign', columns: [col], definition: `FOREIGN KEY (${col}) REFERENCES ${schema}.${ref}(id)`, refSchema: schema, refTable: ref, refColumns: ['id'] })),
    ],
    indexes: [
      { name: `${table}_pkey`, columns: pk, unique: true, primary: true, method: 'btree', definition: `CREATE UNIQUE INDEX ${table}_pkey ON ${schema}.${table} USING btree (${pk.join(', ')})` },
      ...(t.fks ?? []).map(([, col]) => ({ name: `${table}_${col}_idx`, columns: [col], unique: false, primary: false, method: 'btree', definition: `CREATE INDEX ${table}_${col}_idx ON ${schema}.${table} USING btree (${col})` })),
    ],
    triggers: table === 'orders' ? [{ name: 'orders_set_updated_at', definition: 'BEFORE UPDATE ON sales.orders FOR EACH ROW EXECUTE FUNCTION sales.set_updated_at()', enabled: true }] : [],
  };
}

export function ddl(schema: string, name: string) {
  const t = tables[name.toLowerCase()];
  if (!t) return `-- ${schema}.${name}\n`;
  const d = tableDetails(schema, name);
  const lines = t.cols.map((c) => {
    let s = `    ${c.name} ${c.type}`;
    if (c.identity) s += ' GENERATED ALWAYS AS IDENTITY';
    if (c.default) s += ` DEFAULT ${c.default}`;
    if (!c.nullable) s += ' NOT NULL';
    return s;
  });
  lines.push(`    CONSTRAINT ${name}_pkey PRIMARY KEY (${d.primaryKey.join(', ')})`);
  for (const [fk, col, ref] of t.fks ?? []) lines.push(`    CONSTRAINT ${fk} FOREIGN KEY (${col}) REFERENCES ${schema}.${ref}(id)`);
  let out = `CREATE TABLE ${schema}.${name} (\n${lines.join(',\n')}\n);\n\nALTER TABLE ${schema}.${name} OWNER TO app_owner;\n\nCOMMENT ON TABLE ${schema}.${name} IS '${t.comment}';\n`;
  for (const c of t.cols.filter((c) => c.comment)) out += `COMMENT ON COLUMN ${schema}.${name}.${c.name} IS '${c.comment}';\n`;
  for (const ix of d.indexes.filter((i) => !i.primary)) out += `\n${ix.definition};`;
  if (name === 'orders') out += `\n\nCREATE TRIGGER orders_set_updated_at BEFORE UPDATE ON sales.orders\n    FOR EACH ROW EXECUTE FUNCTION sales.set_updated_at();\n\nGRANT SELECT ON sales.orders TO reporting_ro;\n`;
  return out;
}

export function roles() {
  const r = (name: string, o: Record<string, unknown> = {}) => ({
    name, superuser: false, createDb: false, createRole: false, inherit: true, login: true, replication: false, bypassRls: false,
    connLimit: -1, validUntil: '', memberOf: [], members: [], comment: '', system: false, host: '', privileges: [], isRole: false, ...o,
  });
  return [
    r('app_owner', { createDb: true, comment: 'Owner of the application schemas' }),
    r('app_rw', { login: false, isRole: true, members: ['svc_orders', 'svc_billing'] }),
    r('reporting_ro', { login: false, isRole: true, members: ['svc_reporting'] }),
    r('svc_orders', { memberOf: ['app_rw'] }),
    r('svc_billing', { memberOf: ['app_rw'] }),
    r('svc_reporting', { memberOf: ['reporting_ro'] }),
    r('postgres', { superuser: true, createDb: true, createRole: true, replication: true, bypassRls: true, system: true }),
  ];
}

export function completion() {
  const t: Record<string, string[]> = {};
  for (const [n, d] of Object.entries(tables)) t[`sales.${n}`] = d.cols.map((c) => c.name);
  return { schemas: ['sales', 'audit', 'public'], tables: t };
}

// ------------------------------------------------------------------ data and queries

const col = (name: string, type: string, numeric = false) => ({ name, type, numeric });

export function tableData(table: string, req: { limit?: number; offset?: number }) {
  const name = table.toLowerCase();
  const limit = req.limit || 100;
  if (name === 'customers') {
    const rows = customerRows(32);
    return {
      result: {
        command: 'SELECT', rowsAffected: rows.length, truncated: false, durationMs: 14,
        columns: [col('id', 'int8', true), col('name', 'text'), col('email', 'text'), col('country', 'bpchar'), col('segment', 'text'), col('is_active', 'bool'), col('created_at', 'timestamptz')],
        rows,
      },
      keyColumns: ['id'], hiddenCtid: false, editable: true, total: 18_420,
      sql: `SELECT * FROM sales.customers ORDER BY id LIMIT ${limit}`,
    };
  }
  const rows = orderRows(32).map((r) => [r[0], r[1], String(10_240 + (Number(r[0]) % 31) * 7), r[3], r[4], 'EUR', r[5], r[3] === 'delivered' || r[3] === 'shipped' ? r[5] : null]);
  return {
    result: {
      command: 'SELECT', rowsAffected: rows.length, truncated: false, durationMs: 21,
      columns: [col('id', 'int8', true), col('reference', 'text'), col('customer_id', 'int8', true), col('status', 'order_status'), col('total_amount', 'numeric', true), col('currency', 'bpchar'), col('created_at', 'timestamptz'), col('shipped_at', 'timestamptz')],
      rows,
    },
    keyColumns: ['id'], hiddenCtid: false, editable: true, total: 1_284_311,
    sql: `SELECT * FROM sales.${name} ORDER BY id LIMIT ${limit}`,
  };
}

/** Answer of the SQL console: recent orders for a SELECT, a row count otherwise. */
export function query(sql: string) {
  const s = sql.trim().toLowerCase();
  if (s.startsWith('select') || s.startsWith('with')) {
    const rows = orderRows(30);
    return {
      sets: [
        {
          command: 'SELECT', rowsAffected: rows.length, truncated: false, durationMs: 38,
          columns: [col('id', 'int8', true), col('reference', 'text'), col('customer', 'text'), col('status', 'order_status'), col('total_amount', 'numeric', true), col('created_at', 'timestamptz')],
          rows,
        },
      ],
      notices: [], txStatus: 'idle', error: null,
    };
  }
  return { sets: [{ command: 'UPDATE', columns: [], rows: [], rowsAffected: 3, truncated: false, durationMs: 6 }], notices: [], txStatus: 'idle', error: null };
}
