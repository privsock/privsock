import type { TenantInfo } from '../api';

/** Tenant as shown to the user: its full domain. */
export const tenantLabel = (x: TenantInfo) => (x.platformDomain ? `${x.subdomain || x.key}.${x.platformDomain}` : x.subdomain || x.key);
