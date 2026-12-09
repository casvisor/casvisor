// Copyright 2023 The casbin Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

export interface Asset {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  tag: string;
  os: string;
  protocol: string;
  host: string;
  port: number;
  username: string;
  password: string;
  database: string;
  privateKey: string;
  fingerprint: string;
  networkGateway: string;
  /** the platform, built-in or the organization's own, that tells how to manage the accounts of the asset */
  platform?: string;
  /** what the platform's su or enable asks for */
  elevationPassword?: string;
  /** the names of the nodes of the asset tree the asset is in */
  nodes?: string[] | null;
  /** puts the asset before the others in the asset list, smaller first, 0 for no place */
  sortIndex?: number;
  /** the cloud account the asset is synced from, and its server there */
  cloudAccount?: string;
  cloudInstance?: string;
  /** the accounts the signed-in user may connect as, the asset's own account first */
  accounts?: AccountInfo[];
  /** "Browser" to open a Web asset in Casvisor's browser, empty for the reverse proxy */
  webMode?: string;
  webLogin?: WebLogin | null;
}

/** How Casvisor signs in to a website in its browser, with CSS selectors of the sign-in form. */
export interface WebLogin {
  loginUrl: string;
  usernameSelector: string;
  passwordSelector: string;
  nextSelector: string;
  submitSelector: string;
}

/** Posts the events of its organization it subscribes to, as JSON or as a chat bot message. */
export interface Webhook {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  type: string;
  url: string;
  secret: string;
  /** the SMTP server of the Email type, whose password is the secret */
  smtpHost: string;
  smtpPort: number;
  smtpUsername: string;
  smtpFrom: string;
  recipients: string[] | null;
  events: string[] | null;
  isEnabled: boolean;
}

/** Makes zip files of the passwords and private keys Casvisor keeps, encrypted with AES-256, to download or to email on a schedule. */
export interface AccountBackup {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  includeAssets: boolean;
  password: string;
  webhooks: string[] | null;
  cron: string;
  timeZone: string;
  isEnabled: boolean;
  nextRunTime: string;
  lastRunTime: string;
  lastRunStatus: string;
  lastRunMessage: string;
  lastAccountCount: number;
}

/** What a restore of a backup did, or would do, to the assets and to the accounts. */
export interface AccountRestoreReport {
  assets: AssetImportResult[] | null;
  assetSummary: AssetImportSummary;
  accounts: AssetImportResult[] | null;
  accountSummary: AssetImportSummary;
}

/** Decides what happens when the users it covers sign in; the first rule by priority that matches wins. */
export interface LoginRule {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  priority: number;
  users: string[] | null;
  groups: string[] | null;
  clientIps: string[] | null;
  /** 0 is Sunday */
  weekdays: number[] | null;
  /** "HH:mm", both empty for the whole day */
  startTime: string;
  endTime: string;
  timeZone: string;
  methods: string[] | null;
  action: string;
  reviewers: string[] | null;
  isEnabled: boolean;
}

export interface LoginReview {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  user: string;
  clientIp: string;
  clientIpDesc: string;
  userAgent: string;
  method: string;
  rule: string;
  status: string;
  expireTime: string;
  reviewer: string;
  reviewedTime: string;
  comment: string;
}

/** A folder of the asset tree. */
export interface AssetNode {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  parent: string;
  /** the place among the nodes with the same parent, smaller first; 0 goes after them in name order */
  sortIndex?: number;
  /** the assets in the node or below it */
  assetCount: number;
}

export interface AssetImportResult {
  row: number;
  name: string;
  action: "create" | "update" | "skip" | "error";
  message: string;
  changes: string[] | null;
}

/** An account of a cloud provider whose servers Casvisor keeps as assets. */
export interface CloudAccount {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  provider: string;
  accessKey: string;
  accessSecret: string;
  tenantId: string;
  subscriptionId: string;
  projectId: string;
  regions: string[] | null;
  addressType: string;
  linuxUsername: string;
  windowsUsername: string;
  nodePath: string;
  tag: string;
  networkGateway: string;
  syncInterval: number;
  deleteMissing: boolean;
  isEnabled: boolean;
  lastSyncTime: string;
  lastSyncStatus: string;
  lastSyncMessage: string;
}

export interface CloudSyncResult {
  row: number;
  name: string;
  action: "create" | "update" | "skip" | "error" | "missing" | "delete";
  message: string;
  changes: string[] | null;
}

export interface CloudSyncSummary {
  instances: number;
  created: number;
  updated: number;
  skipped: number;
  failed: number;
  missing: number;
  deleted: number;
  createdNodes: number;
}

export interface AssetImportSummary {
  created: number;
  updated: number;
  skipped: number;
  failed: number;
  createdNodes: number;
}

export interface AccountInfo {
  username: string;
  displayName: string;
  isDefault: boolean;
}

export interface AccessRequest {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  user: string;
  assets: string[] | null;
  accounts: string[] | null;
  actions: string[] | null;
  startTime: string;
  endTime: string;
  reason: string;
  status: string;
  reviewer: string;
  reviewedTime: string;
  reviewComment: string;
  permission: string;
}

export interface RequestableAsset {
  name: string;
  displayName: string;
  protocol: string;
  tag: string;
  accounts: string[];
}

export interface AssetAccount {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  asset: string;
  username: string;
  displayName: string;
  description: string;
  password: string;
  privateKey: string;
  isEnabled: boolean;
  autoRotate: boolean;
  rotateIntervalDays: number;
  lastRotatedTime: string;
  rotateStatus: string;
  rotateMessage: string;
  /** the account template the account was created from, if any */
  template?: string;
}

/** A system account to give many assets at once. */
export interface AccountTemplate {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  username: string;
  password: string;
  privateKey: string;
  randomPassword: boolean;
  autoRotate: boolean;
  rotateIntervalDays: number;
  push: boolean;
  assets: string[] | null;
  assetTags: string[] | null;
}

export interface PlatformProtocol {
  name: string;
  port: number;
}

/** A kind of system: its protocols, terminal charset, elevation, how its passwords are changed and what they look like. */
export interface Platform {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  isBuiltIn?: boolean;
  category: string;
  protocols: PlatformProtocol[] | null;
  charset: string;
  elevation: string;
  elevationCommand: string;
  method: string;
  changeCommands: string;
  pushCommands: string;
  promptPattern: string;
  errorPattern: string;
  passwordLength: number;
  passwordUppercase: boolean;
  passwordLowercase: boolean;
  passwordDigits: boolean;
  passwordSymbols: string;
  passwordExclude: string;
  canChangePassword: boolean;
  canPush: boolean;
  canGather: boolean;
}

/** Something wrong with an account of an asset. */
export interface AccountRisk {
  owner: string;
  name: string;
  asset: string;
  username: string;
  kind: string;
  level: string;
  detail: string;
  managed: boolean;
  status: string;
  firstSeenTime: string;
  lastSeenTime: string;
  resolvedTime: string;
  comment: string;
}

export interface AccountRiskScan {
  running: boolean;
  startTime: string;
  endTime: string;
  total: number;
  done: number;
  found: number;
  errors: string[];
}

export interface NetworkGateway {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  host: string;
  port: number;
  username: string;
  password: string;
  privateKey: string;
  fingerprint: string;
  isEnabled: boolean;
  type: string;
  allowedNetworks: string[];
  agentKey?: string;
  agentVersion?: string;
  agentIp?: string;
  lastOnlineTime?: string;
  isOnline?: boolean;
  /** the gateways of a domain reach the same network, the assets using any of them fail over between them */
  domain: string;
  priority: number;
  weight: number;
  healthStatus?: string;
  healthCheckTime?: string;
  latency?: number;
  lastError?: string;
  lastErrorTime?: string;
}

export interface Permission {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  users: string[] | null;
  groups: string[] | null;
  assets: string[] | null;
  assetTags: string[] | null;
  nodes?: string[] | null;
  accounts: string[] | null;
  actions: string[] | null;
  clientIps: string[] | null;
  /** the namespaces of Kubernetes assets the permission covers, all when empty or "*" */
  namespaces?: string[] | null;
  /** only get, list and watch on Kubernetes assets */
  readOnly?: boolean;
  startTime: string;
  endTime: string;
  weekdays?: number[] | null;
  dailyStartTime?: string;
  dailyEndTime?: string;
  timeZone?: string;
  watermark?: boolean;
  isEnabled: boolean;
}

/** A share of a connected session, with the code to join it. */
export interface SessionShare {
  owner: string;
  name: string;
  createdTime: string;
  session: string;
  asset: string;
  creator: string;
  users: string[] | null;
  mode: string;
  code: string;
  expireTime: string;
  isRevoked: boolean;
  failedAttempts: number;
  joinCount: number;
}

export interface Session {
  owner: string;
  name: string;
  createdTime: string;
  startTime: string;
  endTime: string;
  protocol: string;
  asset: string;
  account?: string;
  /** the namespace, pod and container of a Kubernetes session */
  target?: string;
  creator: string;
  clientIp: string;
  userAgent: string;
  clientIpDesc: string;
  userAgentDesc: string;
  status: string;
  mode: string;
  operations: string[] | null;
  watermark?: string;
  recordings: string[] | null;
  [key: string]: any;
}

export interface Record {
  id: number;
  owner: string;
  name: string;
  createdTime: string;
  organization: string;
  clientIp: string;
  userAgent: string;
  user: string;
  method: string;
  requestUri: string;
  action: string;
  language: string;
  object: string;
  response: string;
}

/** A Casdoor user or group offered as a permission subject. */
export interface Principal {
  name: string;
  displayName: string;
}

export interface SshKey {
  owner: string;
  name: string;
  createdTime: string;
  displayName: string;
  user: string;
  publicKey: string;
  fingerprint: string;
  lastUsedTime: string;
}

export interface AgentToken {
  owner: string;
  name: string;
  createdTime: string;
  displayName: string;
  user: string;
  /** the assets the agent may reach, any the user may reach when empty */
  assets: string[] | null;
  readOnly: boolean;
  clientIp: string;
  expireTime: string;
  lastUsedTime: string;
}

export interface SshGateway {
  enabled: boolean;
  host: string;
  port: string;
  fingerprint: string;
  /** whether mstsc can open RDP assets through the Remote Desktop Gateway */
  rdGateway?: boolean;
  /** where database clients reach MySQL and PostgreSQL assets, a port being "" when it is off */
  dbProxy?: {host: string; mysqlPort: string; postgresqlPort: string};
}

/** A database token as it is listed, without the token itself. */
export interface DatabaseToken {
  id: string;
  kind: string;
  user: string;
  asset: string;
  account: string;
  clientIp: string;
  hint: string;
  createdTime: string;
  expireTime: string;
  lastUsedTime: string;
  lastUsedIp: string;
  sessions: number;
}

export interface SessionFile {
  name: string;
  size: number;
  mode: string;
  isDir: boolean;
  isLink: boolean;
  modifiedTime: string;
}

export interface CommandRule {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  pattern: string;
  action: string;
  users: string[] | null;
  groups: string[] | null;
  assets: string[] | null;
  assetTags: string[] | null;
  /** the administrators who may approve what a Review rule holds, all of them when empty */
  reviewers?: string[] | null;
  adminOnly?: boolean;
  isEnabled: boolean;
}

/** A command that a Review rule holds until an administrator approves it. */
export interface CommandReview {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  session: string;
  asset: string;
  user: string;
  operator: string;
  clientIp: string;
  protocol: string;
  text: string;
  rule: string;
  status: string;
  expireTime: string;
  reviewer: string;
  reviewedTime: string;
  comment: string;
}

export interface Command {
  owner: string;
  name: string;
  createdTime: string;
  session: string;
  asset: string;
  user: string;
  operator?: string;
  clientIp: string;
  text: string;
  action: string;
  rule: string;
  /** the review of a command a Review rule held, and who decided it */
  review?: string;
  reviewer?: string;
  protocol: string;
  rowCount: number;
  /** the HTTP status of a request in a web session */
  statusCode?: number;
  duration: number;
  error: string;
}

export interface SqlResult {
  id: string;
  statement: string;
  columns: {name: string; type: string}[] | null;
  rows: (string | null)[][] | null;
  rowCount: number;
  truncated: boolean;
  duration: number;
  error: string;
  action: string;
  rule: string;
  /** The default database after the statement, when the statement changed it. */
  database?: string;
}

export interface DatabaseTable {
  schema: string;
  name: string;
  type: string;
}

export interface DatabaseColumn {
  name: string;
  type: string;
  key: string;
  nullable: boolean;
}

export interface PatchUpdate {
  id: string;
  title: string;
  kb: string;
  category: string;
  severity: string;
  isSecurity: boolean;
  currentVersion: string;
  newVersion: string;
  rebootRequired: boolean;
}

export interface PatchStatus {
  owner: string;
  name: string;
  updatedTime: string;
  platform: string;
  os: string;
  manager: string;
  updates: PatchUpdate[] | null;
  updateCount: number;
  securityCount: number;
  rebootRequired: boolean;
  scannedTime: string;
  message: string;
  job: string;
  jobType: string;
  displayName: string;
  host: string;
  tag: string;
}

export interface PatchJob {
  owner: string;
  name: string;
  createdTime: string;
  endTime: string;
  asset: string;
  type: string;
  updates: string[] | null;
  user: string;
  status: string;
  message: string;
  output: string;
}

export interface LocalUser {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  email: string;
  groups: string[] | null;
  isAdmin: boolean;
  isForbidden: boolean;
  password: string;
  lastSigninTime: string;
  mfaEnabled?: boolean;
}

/** How a task of a playbook went on an asset. */
export interface PlaybookTaskResult {
  play: string;
  name: string;
  module: string;
  handler?: boolean;
  status: string;
  ignored?: boolean;
  msg?: string;
  rc?: number;
  output?: string;
  items?: {label: string; status: string; msg?: string}[];
  startTime: string;
  endTime: string;
}

export interface JobFile {
  key: string;
  name: string;
  size: number;
}

export interface JobResult {
  owner: string;
  job: string;
  asset: string;
  displayName: string;
  host: string;
  session: string;
  status: string;
  exitCode: number;
  output: string;
  error: string;
  rule: string;
  startTime: string;
  endTime: string;
  tasks?: PlaybookTaskResult[] | null;
}

export interface Job {
  owner: string;
  name: string;
  createdTime: string;
  displayName: string;
  type: string;
  assets: string[] | null;
  assetTags: string[] | null;
  assetNodes: string[] | null;
  content: string;
  scriptType: string;
  fileKey: string;
  fileName: string;
  fileSize: number;
  filePath: string;
  /** the extra variables of a playbook, in YAML or JSON */
  variables: string;
  /** the files the tasks of a playbook use */
  files: JobFile[] | null;
  checkMode: boolean;
  timeout: number;
  concurrency: number;
  user: string;
  clientIp: string;
  status: string;
  startTime: string;
  endTime: string;
  message: string;
  total: number;
  succeeded: number;
  failed: number;
  /** the job schedule that started the job, if any */
  schedule?: string;
  results?: JobResult[] | null;
}

/** Allows or rejects ways to connect to assets, for the users, assets and accounts it covers. */
export interface ConnectRule {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  priority: number;
  users: string[] | null;
  groups: string[] | null;
  assets: string[] | null;
  assetTags: string[] | null;
  accounts: string[] | null;
  methods: string[] | null;
  action: string;
  isEnabled: boolean;
}

/** Starts a job on a cron schedule, as the administrator who last saved it. */
export interface JobSchedule {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  type: string;
  assets: string[] | null;
  assetTags: string[] | null;
  assetNodes: string[] | null;
  content: string;
  scriptType: string;
  fileKey: string;
  fileName: string;
  fileSize: number;
  filePath: string;
  variables: string;
  files: JobFile[] | null;
  checkMode: boolean;
  timeout: number;
  concurrency: number;
  cron: string;
  timeZone: string;
  isEnabled: boolean;
  user: string;
  userGroups: string[] | null;
  nextRunTime: string;
  lastRunTime: string;
  lastJob: string;
  lastRunStatus: string;
  lastRunMessage: string;
}

export interface KubernetesPod {
  name: string;
  phase: string;
  node: string;
  containers: string[];
  createdTime: string;
}

export interface KubernetesPods {
  namespaces: string[];
  namespace: string;
  /** set when the user may only read the namespace, without shells or file transfers */
  readOnly?: boolean;
  pods: KubernetesPod[];
}

export type ReportSection = "login" | "session" | "command" | "file" | "approval" | "account" | "asset";

/** An audit report kept to be downloaded or emailed on a schedule. */
export interface Report {
  owner: string;
  name: string;
  createdTime: string;
  updatedTime: string;
  displayName: string;
  description: string;
  period: string;
  sections: ReportSection[] | null;
  language: string;
  weekdays: number[] | null;
  workStartTime: string;
  workEndTime: string;
  webhooks: string[] | null;
  cron: string;
  timeZone: string;
  isEnabled: boolean;
  nextRunTime: string;
  lastRunTime: string;
  lastRunStatus: string;
  lastRunMessage: string;
}

export interface ReportItem {
  name: string;
  count: number;
  failed?: number;
  blocked?: number;
  uploads?: number;
  downloads?: number;
  seconds?: number;
}

export interface ReportEvent {
  time: string;
  user: string;
  clientIp?: string;
  asset?: string;
  action: string;
  detail?: string;
  seconds?: number;
}

export interface ReportReviews {
  total: number;
  pending: number;
  approved: number;
  rejected: number;
  cancelled: number;
  expired: number;
  revoked: number;
}

export interface ReportData {
  owner: string;
  period: string;
  startTime: string;
  endTime: string;
  timeZone: string;
  workingHours: string;
  weekdays: number[];
  workStartTime: string;
  workEndTime: string;
  generatedTime: string;
  sections: ReportSection[];
  login?: {
    succeeded: number;
    failed: number;
    offHours: number;
    rejected: number;
    reviewed: number;
    mfaRequired: number;
    users: ReportItem[];
    clientIps: ReportItem[];
    events: ReportEvent[];
  };
  session?: {
    total: number;
    active: number;
    users: number;
    assets: number;
    seconds: number;
    byUser: ReportItem[];
    byAsset: ReportItem[];
    byProtocol: ReportItem[];
    longest: ReportEvent[];
  };
  command?: {
    total: number;
    blocked: number;
    alerted: number;
    reviewed: number;
    rules: ReportItem[];
    byUser: ReportItem[];
    events: ReportEvent[];
  };
  file?: {
    uploads: number;
    downloads: number;
    byUser: ReportItem[];
    byAsset: ReportItem[];
    events: ReportEvent[];
  };
  approval?: {
    accessRequests: ReportReviews;
    loginReviews: ReportReviews;
    commandReviews: ReportReviews;
    requesters: ReportItem[];
    reviewers: ReportItem[];
    events: ReportEvent[];
  };
  account?: {
    rotated: number;
    rotateFailed: number;
    pushed: number;
    pushFailed: number;
    newRisks: number;
    resolvedRisks: number;
    openRisks: number;
    ignoredRisks: number;
    riskKinds: ReportItem[];
    events: ReportEvent[];
  };
  asset?: {
    total: number;
    added: number;
    deleted: number;
    byProtocol: ReportItem[];
    permissions: number;
    permissionsAdded: number;
    permissionsUpdated: number;
    permissionsDeleted: number;
    events: ReportEvent[];
    permissionEvents: ReportEvent[];
  };
}

/** A kubeconfig for kubectl that is still valid; its requests are listed in its session. */
export interface KubernetesToken {
  owner: string;
  name: string;
  createdTime: string;
  user: string;
  asset: string;
  account: string;
  session: string;
  clientIp: string;
  expireTime: string;
}

/** A kubeconfig just issued, with the token in it, which is shown only once. */
export interface Kubeconfig {
  name: string;
  kubeconfig: string;
  server: string;
  expireTime: string;
}
