import { request } from './client';

export function databaseCatalog<Row>(
  engine: 'mysql' | 'postgresql' | 'mongodb',
  instanceIds: string[],
  page: number,
  size: number,
  keyword: string,
  signal?: AbortSignal,
) {
  const params = new URLSearchParams({
    page: String(page),
    page_size: String(size),
    keyword,
  });
  for (const id of instanceIds) params.append('instance', id);
  return request<{
    list: (Row & { instanceId: string })[];
    total: number;
    failed: { instanceId: string; message: string }[];
  }>(`/api/db/catalog/${engine}`, { params, signal });
}
import type { Application } from './software';
export type Server = {
  local: boolean;
  containerClient: boolean;
  instanceId?: string;
  version?: string;
  running?: boolean;
  id: string;
  name: string;
  type: 'mysql' | 'mariadb';
  network: 'tcp' | 'unix';
  host: string;
  port: number;
  socketPath: string;
  username: string;
  hasPassword: boolean;
  caConfigured: boolean;
  tls: { mode: 'verify' | 'disabled'; serverName: string };
};
export type ServerInput = Omit<
  Server,
  | 'id'
  | 'local'
  | 'containerClient'
  | 'hasPassword'
  | 'caConfigured'
  | 'instanceId'
  | 'version'
  | 'running'
> & {
  serverId?: string;
  password?: string;
  tls: Server['tls'] & { caCert?: string };
};
export type Database = {
  createdAt?: string;
  username: string;
  userHost: string;
  userHosts?: string[];
  localAccess?: boolean;
  hasPassword: boolean;
  backupCount: number;
  remark: string;
  name: string;
  charset: string;
  collation: string;
  size: number;
  tableCount: number;
  system: boolean;
};
export type DBUser = {
  username: string;
  host: string;
  grants: string[];
  editable: boolean;
};
export type DBEnv = {
  application: Application;
  localType: 'mysql' | 'mariadb' | null;
  localInstalled: boolean;
  localRunning: boolean | null;
  clientInstalled: boolean;
  backupClientInstalled: boolean;
  socketPath: string | null;
  activeTaskId: string | null;
};
export const servers = () => request<Server[]>('/api/db/servers');
export const environment = () => request<DBEnv>('/api/db/env');
export const databaseList = (id: string) =>
  request<Database[]>(`/api/db/servers/${id}/databases`);
export const userList = (id: string) =>
  request<DBUser[]>(`/api/db/servers/${id}/users`);
export const charsetList = (id: string) =>
  request<{ list: { charset: string; collations: string[] }[] }>(
    `/api/db/servers/${id}/charsets`,
  );
export const saveServer = (id: string | undefined, data: ServerInput) =>
  request<{ id: string }>(`/api/db/servers${id ? `/${id}` : ''}`, {
    method: id ? 'PUT' : 'POST',
    data,
  });
export const testServer = (data: ServerInput) =>
  request<{ version: string }>('/api/db/servers/test', {
    method: 'POST',
    data,
  });
export const install = (id: string) =>
  request<{ taskId: string }>('/api/software/install', {
    method: 'POST',
    data: { id },
  });

const diagnosticsPath = (engine: string, id: string, view: string) =>
  `/api/db/instances/${engine}/${id}/diagnostics/${view}`;

export type DatabaseMetrics = {
  metrics?: Record<string, string>;
  variables?: Record<string, string>;
  sampledAt?: number;
  binlogFile?: string;
  binlogPosition?: string;
};

export type DatabaseTuning = {
  hostMemory: number;
  available: number;
  instanceLimit: number;
  profiles: {
    id: 'conservative' | 'balanced';
    values: Record<string, string>;
  }[];
};

export type SlowQueryAnalysis = {
  source: 'FILE' | 'TABLE' | 'NONE';
  truncated: boolean;
  samples: number;
  totalSeconds: number;
  groups: {
    id: string;
    statement: string;
    count: number;
    totalSeconds: number;
    maxSeconds: number;
    rowsExamined: number;
  }[];
};
export type BinaryLog = { name: string; size: number; updatedAt?: string };

export const databaseDiagnostics = <T>(
  engine: string,
  id: string,
  view: string,
  signal?: AbortSignal,
) =>
  request<T>(diagnosticsPath(engine, id, view), { signal, silentError: true });

export const purgeMySQLBinaryLog = (id: string, name: string) =>
  request(diagnosticsPath('mysql', id, 'binlog'), {
    method: 'DELETE',
    data: { name },
  });

export type ImportFile = {
  name: string;
  modTime: string;
  size: number;
  backupId?: string;
};

export const databaseImportPath = (serverId: string, database: string) =>
  `/api/db/servers/${encodeURIComponent(serverId)}/databases/${encodeURIComponent(database)}/import-files`;

export type DBSession = {
  id: number;
  user: string;
  host: string;
  db: string;
  command: string;
  time: number;
  state: string;
  info: string;
};

export type DBTableInfo = {
  name: string;
  engine: string;
  rows: number;
  size: number;
};

export const databaseSessions = (serverId: string) =>
  request<{ engine: string; list: DBSession[] }>(
    `/api/db/servers/${encodeURIComponent(serverId)}/sessions`,
    { silentError: true },
  );

export const killDatabaseSession = (serverId: string, pid: number) =>
  request<{ killed: number }>(
    `/api/db/servers/${encodeURIComponent(serverId)}/sessions/${pid}/kill`,
    { method: 'POST' },
  );

export const databaseTables = (serverId: string, db: string) =>
  request<{ list: DBTableInfo[] }>(
    `/api/db/servers/${encodeURIComponent(serverId)}/databases/${encodeURIComponent(db)}/tables`,
    { silentError: true },
  );

export const backupDatabaseTables = (
  serverId: string,
  db: string,
  tables: string[],
) =>
  request<{
    id?: string;
    filename: string;
    path: string;
    size: number;
    tables: string[];
  }>(
    `/api/db/servers/${encodeURIComponent(serverId)}/databases/${encodeURIComponent(db)}/backup-tables`,
    { method: 'POST', data: { tables } },
  );

export type MySQLDatabaseSummary = {
  name: string;
  tables: number;
  sizeBytes: number;
  username?: string;
};

export type MySQLPrimaryEntry = {
  id: string;
  name?: string;
  host: string;
  port: number;
  allowedHost?: string;
  username: string;
  databases?: string[];
  hasToken?: boolean;
  active: boolean;
  createdAt: string;
};

export type MySQLSiblingInstance = {
  id: string;
  name: string;
  version: string;
  port: number;
  networkReady: boolean;
};

export type MySQLReplicationUser = {
  username: string;
  host: string;
  sslType: string;
};

export type MySQLConnectedReplica = {
  serverId: number;
  host: string;
  port: number;
  uuid: string;
};

export type MySQLReplicaStatus = {
  id: string;
  name?: string;
  channel: string;
  configured: boolean;
  running: boolean;
  sourceHost: string;
  sourcePort: number;
  sourceUser: string;
  sourceUuid?: string;
  ioRunning: string;
  sqlRunning: string;
  secondsBehindSource: number | null;
  sourceLogFile: string;
  readSourceLogPos: string;
  relaySourceLogFile: string;
  execSourceLogPos: string;
  retrievedGtidSet: string;
  executedGtidSet: string;
  autoPosition: boolean;
  sslAllowed: string;
  caConfigured: boolean;
  replicateDoDbs?: string[];
  readOnly: boolean;
  syncPhase?: 'cloning' | 'ready' | 'failed' | '';
  syncError?: string;
  lastIOError: string;
  lastSQLError: string;
  lastErrno: string;
  createdAt?: string;
};

export type MySQLReplicationState = {
  instanceId: string;
  instanceName: string;
  version: string;
  running: boolean;
  port: number;
  remoteAccess: boolean;
  configRevision: string;
  role: 'standalone' | 'primary' | 'replica' | 'primary_and_replica';
  serverId: number;
  serverUuid: string;
  logBin: boolean;
  binlogFormat: string;
  gtidMode: string;
  enforceGtidConsistency: string;
  readOnly: boolean;
  superReadOnly: boolean;
  haveSsl: string;
  tlsCaCert?: string;
  publicIp?: string;
  replicateDoDbs?: string[];
  databases: MySQLDatabaseSummary[];
  siblingInstances: MySQLSiblingInstance[];
  primary: {
    binlogFile: string;
    binlogPosition: string;
    executedGtidSet: string;
    replicas: MySQLConnectedReplica[];
    users: MySQLReplicationUser[];
    entries: MySQLPrimaryEntry[];
  };
  replicas: MySQLReplicaStatus[];
};

export type MySQLReplicationSourceTestResult = {
  version: string;
  serverId: number;
  serverUuid: string;
  logBin: boolean;
  gtidMode: string;
  haveSsl: string;
  binlogFile: string;
  binlogPosition: string;
  executedGtidSet: string;
  serverIdCollision: boolean;
};

const mysqlReplicationPath = (instanceId: string) =>
  `/api/db/instances/mysql/${encodeURIComponent(instanceId)}/replication`;

export const mysqlReplicationState = (
  instanceId: string,
  signal?: AbortSignal,
) =>
  request<MySQLReplicationState>(mysqlReplicationPath(instanceId), { signal });

export const saveMySQLReplicationConfig = (
  instanceId: string,
  data: {
    revision: string;
    serverId: number;
    enableBinlog: boolean;
    enableGtid: boolean;
    readOnly: boolean;
    restart: boolean;
  },
) =>
  request<{ restarted: boolean; state: MySQLReplicationState }>(
    `${mysqlReplicationPath(instanceId)}/config`,
    { method: 'PUT', data },
  );

export const createMySQLReplicationUser = (
  instanceId: string,
  data: {
    username: string;
    password: string;
    host: string;
    requireSsl: boolean;
  },
) =>
  request<MySQLReplicationState>(`${mysqlReplicationPath(instanceId)}/users`, {
    method: 'POST',
    data,
  });

export const deleteMySQLReplicationUser = (
  instanceId: string,
  data: { username: string; host: string },
) =>
  request<MySQLReplicationState>(`${mysqlReplicationPath(instanceId)}/users`, {
    method: 'DELETE',
    data,
  });

export const testMySQLReplicationSource = (
  instanceId: string,
  data: {
    channel?: string;
    sourceHost: string;
    sourcePort: number;
    sourceUser: string;
    sourcePassword: string;
    tlsMode: 'disabled' | 'encrypted' | 'verify_ca' | 'verify_identity';
    caCert?: string;
  },
) =>
  request<MySQLReplicationSourceTestResult>(
    `${mysqlReplicationPath(instanceId)}/source/test`,
    { method: 'POST', data },
  );

export const configureMySQLReplicationSource = (
  instanceId: string,
  data: {
    channel?: string;
    sourceHost: string;
    sourcePort: number;
    sourceUser: string;
    sourcePassword: string;
    mode: 'gtid' | 'binlog';
    sourceLogFile?: string;
    sourceLogPos?: number;
    tlsMode: 'disabled' | 'encrypted' | 'verify_ca' | 'verify_identity';
    caCert?: string;
    startAfter: boolean;
  },
) =>
  request<MySQLReplicationState>(`${mysqlReplicationPath(instanceId)}/source`, {
    method: 'POST',
    data,
  });

export const controlMySQLReplication = (
  instanceId: string,
  data: {
    action: 'start' | 'stop' | 'reset' | 'readonly' | 'readwrite';
    channel?: string;
  },
) =>
  request<MySQLReplicationState>(`${mysqlReplicationPath(instanceId)}/action`, {
    method: 'POST',
    data,
  });

export const initMySQLReplicationTLS = (instanceId: string, restart: boolean) =>
  request<{
    caCert: string;
    restarted: boolean;
    state: MySQLReplicationState;
  }>(`${mysqlReplicationPath(instanceId)}/tls/init`, {
    method: 'POST',
    data: { restart },
  });

export type MySQLPairingCreateResult = {
  entry: MySQLPrimaryEntry;
  token: string;
  restarted: boolean;
  databases?: string[];
  host: string;
  port: number;
  state: MySQLReplicationState;
};

export type MySQLPairingInspectResult = {
  host: string;
  port: number;
  serverId: number;
  version: string;
  localVersion: string;
  versionWarning?: string;
  gtidMode: string;
  haveSsl: string;
  databases?: string[];
  remoteDatabases?: string[];
  conflictingDatabases?: string[];
  conflictingChannels?: string[];
  mergeChannel?: string;
  mergeChannelName?: string;
};

export type MySQLPairingApplyResult = {
  restarted: boolean;
  async?: boolean;
  merged?: boolean;
  channel?: string;
  clonedDatabases?: string[];
  state: MySQLReplicationState;
};

export const createMySQLPairingToken = (
  instanceId: string,
  data: {
    name?: string;
    host: string;
    port: number;
    allowedHost?: string;
    databases: string[];
    enableRemoteAccess: boolean;
  },
) =>
  request<MySQLPairingCreateResult>(
    `${mysqlReplicationPath(instanceId)}/pair/create`,
    { method: 'POST', data },
  );

export const deleteMySQLPairingEntry = (instanceId: string, pairId: string) =>
  request<MySQLReplicationState>(
    `${mysqlReplicationPath(instanceId)}/pair/${encodeURIComponent(pairId)}`,
    { method: 'DELETE' },
  );

export const revealMySQLPairingToken = (instanceId: string, pairId: string) =>
  request<{ token: string }>(
    `${mysqlReplicationPath(instanceId)}/pair/${encodeURIComponent(pairId)}/reveal`,
    { method: 'POST' },
  );

export type RedisReplicaPeer = {
  id: string;
  ip: string;
  port: number;
  state: string;
  offset: number;
  lag: number;
};

export type RedisReplicationStatus = {
  instance: string;
  running: boolean;
  port: number;
  remoteAccess: boolean;
  passwordConfigured: boolean;
  role: string;
  stateKnown: boolean;
  statusError?: string;
  connectedSlaves: number;
  slaves: RedisReplicaPeer[];
  masterHost?: string;
  masterPort?: number;
  masterLinkStatus?: string;
  masterLastIOSeconds: number;
  masterSyncInProgress: boolean;
  masterReplOffset: number;
  slaveReplOffset: number;
  slaveReadOnly: boolean;
  configuredReplicaHost?: string;
  configuredReplicaPort?: number;
  hasSavedPairing: boolean;
  savedPairingHost?: string;
  savedPairingPort?: number;
  savedPairingPublicTLS?: boolean;
  publicTLSSupported?: boolean;
  replicationTlsHost?: string;
  replicationTlsPort?: number;
};

const redisReplicationPath = (instanceId: string) =>
  `/api/db/instances/redis/${encodeURIComponent(instanceId)}/replication`;

export const redisReplicationStatus = (
  instanceId: string,
  signal?: AbortSignal,
) =>
  request<RedisReplicationStatus>(redisReplicationPath(instanceId), {
    signal,
    silentError: true,
  });

export const createRedisPairingToken = (
  instanceId: string,
  data: {
    host: string;
    port?: number;
    enableRemoteAccess?: boolean;
    replicaIps?: string[];
    publicTLS?: boolean;
  },
) =>
  request<{ token: string; host: string; port: number; hasPassword: boolean }>(
    `${redisReplicationPath(instanceId)}/pair`,
    { method: 'POST', data },
  );

export const revealRedisPairingToken = (instanceId: string) =>
  request<{
    token: string;
    host?: string;
    port?: number;
    publicTLS?: boolean;
    allowlist?: string[];
  }>(`${redisReplicationPath(instanceId)}/pair/reveal`, {
    method: 'POST',
  });

export const inspectRedisPairingToken = (instanceId: string, token: string) =>
  request<{ host: string; port: number; hasPassword: boolean }>(
    `${redisReplicationPath(instanceId)}/inspect`,
    { method: 'POST', data: { token } },
  );

export const joinRedisReplica = (
  instanceId: string,
  data: {
    token?: string;
    host?: string;
    port?: number;
    username?: string;
    password?: string;
    readOnly?: boolean;
    replaceData?: boolean;
  },
) =>
  request<RedisReplicationStatus>(`${redisReplicationPath(instanceId)}/join`, {
    method: 'POST',
    data,
  });

export const setRedisReplicaReadOnly = (
  instanceId: string,
  readOnly: boolean,
) =>
  request<RedisReplicationStatus>(
    `${redisReplicationPath(instanceId)}/readonly`,
    { method: 'PUT', data: { readOnly } },
  );

export const getRedisInstancePassword = (
  instanceId: string,
  signal?: AbortSignal,
) =>
  request<{ password: string }>(
    `/api/db/instances/redis/${encodeURIComponent(instanceId)}/password`,
    { signal },
  );

export const updateRedisInstancePassword = (
  instanceId: string,
  password: string,
) =>
  request<{ password: string }>(
    `/api/db/instances/redis/${encodeURIComponent(instanceId)}/password`,
    { method: 'PUT', data: { password } },
  );

export const inspectMySQLPairingToken = (instanceId: string, token: string) =>
  request<MySQLPairingInspectResult>(
    `${mysqlReplicationPath(instanceId)}/pair/inspect`,
    { method: 'POST', data: { token } },
  );

export const applyMySQLPairingToken = (
  instanceId: string,
  data: {
    name?: string;
    token: string;
    syncExistingData: boolean;
    readOnly: boolean;
  },
) =>
  request<MySQLPairingApplyResult>(
    `${mysqlReplicationPath(instanceId)}/pair/apply`,
    { method: 'POST', data },
  );

export const connectMySQLSibling = (
  instanceId: string,
  data: {
    name?: string;
    sourceInstanceId: string;
    databases: string[];
    syncExistingData: boolean;
    readOnly: boolean;
  },
) =>
  request<MySQLPairingApplyResult>(
    `${mysqlReplicationPath(instanceId)}/pair/connect-sibling`,
    { method: 'POST', data },
  );
