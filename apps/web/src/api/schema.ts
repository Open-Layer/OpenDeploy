// Code generated from the declarations of the API. DO NOT EDIT.
// Change the operations in apps/server/internal/api and run "make generate".

export interface AccessModel {
  /** Every permission, in the order of the table of the security model. */
  permissions: string[];
  /** The roles, from the one that can do everything to the one that only sees. */
  roles: RoleInfo[];
}

export interface AccountUpdate {
  displayName?: string;
  /** Empty follows the language of the browser. */
  locale?: "" | "en" | "es";
  theme?: "light" | "dark" | "system";
}

export interface Alert {
  /** Null while the problem is there. */
  endedAt: string | null;
  /** What it says, as the percentage of a disk. The kind decides its names. */
  facts: Record<string, string>;
  id: number;
  /** One of the kinds of alerts/rules. */
  kind: string;
  server: number;
  /** Empty for the server of the panel without a name. */
  serverName: string;
  /** Who does not want to hear more about it, or empty. */
  silencedBy: string;
  startedAt: string;
  /** What it is about, as the name of a container. */
  subject: string;
}

export interface AlertPage {
  /** What before needs for the part that follows, or zero when there is no more. */
  next: number;
  /** The ones of now, from the newest. Only the first part has them. */
  open: Alert[];
  /** The ones that ended in the last 90 days, from the newest. */
  past: Alert[];
}

export interface AlertRule {
  enabled: boolean;
  kind: "server_cpu" | "server_memory" | "server_disk" | "server_offline" | "container_stopped" | "container_unhealthy" | "check_failed" | "certificate_ending" | "backup_failed" | "deploy_failed" | "image_outdated";
  /** A percentage, or a number of days for a certificate. Zero for a kind that has none. */
  limit: number;
  /** How long it lasts before there is an alert. Zero for a kind that has none. */
  minutes: number;
}

export interface AlertRules {
  rules: AlertRule[];
}

export interface AlertSilence {
  /** With true, nobody receives more messages about it, also when it ends. */
  silent: boolean;
}

export interface AuditDetail {
  name: string;
  value: string;
}

export interface AuditEntry {
  /** The operation of the API. "access.read" is seeing something without permission, and "access.recover" the command that gives a new password on the server. */
  action: string;
  at: string;
  /** The code of the error, or empty. The one of a field has its name before, as days.too_large. */
  code: string;
  /** What it was about. */
  facts: AuditDetail[];
  id: number;
  /** Whether the panel knew that it was that user. If not, the name is the account that somebody tried to use. */
  known: boolean;
  /** The last time, when the same problem repeated. */
  lastAt: string;
  outcome: "done" | "refused" | "failed";
  /** The address that it came from. */
  remote: string;
  /** Zero when it is about none. */
  server: number;
  /** The name that the server had then. */
  serverName: string;
  /** How many times the same problem repeated in one hour. */
  times: number;
  /** The name of the token that did it, or empty. */
  token: string;
  /** The email of who did it. It can be empty. */
  user: string;
}

export interface AuditPage {
  entries: AuditEntry[];
  /** What before needs for the part that follows, or zero when there is no more. */
  next: number;
}

export interface AuditPeople {
  /** Also the ones of users that do not exist anymore. */
  users: string[];
}

export interface Backup {
  /** It does nothing since v1.1.0: there is no limit. */
  bandwidth?: number;
  /** It does nothing since v1.1.0: each copy is an archive that is always compressed. */
  compress?: boolean;
  createdAt: string;
  /** The one of the month. A month without it uses its last one. */
  day?: number;
  /** Whether it runs alone. */
  enabled: boolean;
  /** Empty is only by hand, and cron is what schedule says. */
  every?: "" | "hour" | "day" | "week" | "month" | "cron";
  /** What is not copied. With / at the start, a pattern is only for the main folder. With / at the end, it is what a folder has. */
  exclude?: string[];
  /** The one of its copies, in every place. */
  folder: string;
  hour?: number;
  id: number;
  /** How many copies stay. Only for versions. */
  keep?: number;
  /** Some volumes, a stack with its volumes and its file, everything that the server has, or the panel itself. The last two need the permission host.access. */
  kind: "volumes" | "stack" | "server" | "panel";
  /** Its last copy, or nothing. */
  last: BackupRun | null;
  minute?: number;
  /** With versions, the place has the last ones, and each one is complete. With mirror, it only has the last one. */
  mode: "versions" | "mirror";
  name: string;
  nextAt: string | null;
  /** Where the copies go. Each one has its own copy. */
  places: number[];
  /** Whether it has something of who has access to the server. Then it needs the permission host.access. */
  protected: boolean;
  /** When it runs, as a line of cron with five fields, in UTC. Without it, the fields after it say when, as in v1.0.0. In an answer, it is empty when it only runs by hand. */
  schedule?: string;
  stack?: string;
  /** Stops the containers that use the volumes while the last part of the copy runs. A database needs it. */
  stop?: boolean;
  updatedAt: string;
  volumes?: string[];
  /** Zero is Sunday. */
  weekday?: number;
  /** The time zone of the hour. Without it, UTC. */
  zone?: string;
}

export interface BackupFields {
  /** It does nothing since v1.1.0: there is no limit. */
  bandwidth?: number;
  /** It does nothing since v1.1.0: each copy is an archive that is always compressed. */
  compress?: boolean;
  /** The one of the month. A month without it uses its last one. */
  day?: number;
  /** Whether it runs alone. */
  enabled: boolean;
  /** Empty is only by hand, and cron is what schedule says. */
  every?: "" | "hour" | "day" | "week" | "month" | "cron";
  /** What is not copied. With / at the start, a pattern is only for the main folder. With / at the end, it is what a folder has. */
  exclude?: string[];
  hour?: number;
  /** How many copies stay. Only for versions. */
  keep?: number;
  /** Some volumes, a stack with its volumes and its file, everything that the server has, or the panel itself. The last two need the permission host.access. */
  kind: "volumes" | "stack" | "server" | "panel";
  minute?: number;
  /** With versions, the place has the last ones, and each one is complete. With mirror, it only has the last one. */
  mode: "versions" | "mirror";
  name: string;
  /** Where the copies go. Each one has its own copy. */
  places: number[];
  /** When it runs, as a line of cron with five fields, in UTC. Without it, the fields after it say when, as in v1.0.0. In an answer, it is empty when it only runs by hand. */
  schedule?: string;
  stack?: string;
  /** Stops the containers that use the volumes while the last part of the copy runs. A database needs it. */
  stop?: boolean;
  volumes?: string[];
  /** Zero is Sunday. */
  weekday?: number;
  /** The time zone of the hour. Without it, UTC. */
  zone?: string;
}

export interface BackupPlace {
  /** The other server, or the address of the storage. */
  address: string;
  /** The module of rsync, or the bucket. */
  area: string;
  createdAt: string;
  /** The one of the other server. Only for SSH. */
  fingerprint: string;
  /** What the requests to a storage of S3 also have. */
  flags: string[];
  id: number;
  /** Another server over SSH, a service of rsync, a folder of the server, or a storage that speaks S3. */
  kind: "ssh" | "rsync" | "folder" | "s3";
  name: string;
  /** Always real since v1.1.0: a copy is an archive, which keeps the owner of each file in every place. */
  owners: "real" | "saved" | "lost";
  path: string;
  port: number;
  /** The line that the other server has in ~/.ssh/authorized_keys. Only for SSH. */
  publicKey: string;
  region: string;
  /** The only server that can use it, or zero when all of them can. */
  server: number;
  updatedAt: string;
  /** The user, or the public one of the two keys of the storage. The API never returns the password. */
  username: string;
}

export interface BackupPlaceCheck {
  /** For S3, as https://s3.eu-west-1.amazonaws.com. */
  address?: string;
  /** The module of rsync, or the bucket. */
  area?: string;
  /** The one that backupPlaces.check returned. Without it, or with another one, a place of SSH is not stored. */
  fingerprint?: string;
  /** Only for S3. Some flags of rclone, as people know them: --s3-storage-class, --s3-acl, --s3-server-side-encryption, --s3-sse-kms-key-id, --s3-force-path-style, --s3-requester-pays, --s3-chunk-size, --header and --header-upload. The panel does not run rclone. */
  flags?: string[];
  /** A stored place, to try it with these changes. */
  id?: number;
  /** The key that backupPlaces.createKey returned. Only for a new place of SSH, or to change its key. */
  key?: string;
  /** It cannot change later, nor the module, the bucket and the folder: the copies are there. */
  kind: "ssh" | "rsync" | "folder" | "s3";
  name: string;
  /** The folder. In another server, one that does not start with / is inside of the one of the user. */
  path?: string;
  /** Without it, 22 for SSH and 873 for rsync. */
  port?: number;
  /** Only for S3. Without it, us-east-1. */
  region?: string;
  /** The password of rsync, or the secret one of the two keys of the storage. Without it, a place that exists keeps its own, if it is for the same address and user. */
  secret?: string;
  /** The only server that can use it. Zero is every server. A folder needs one. */
  server?: number;
  /** The user, or the public one of the two keys of the storage. */
  username?: string;
}

export interface BackupPlaceFields {
  /** For S3, as https://s3.eu-west-1.amazonaws.com. */
  address?: string;
  /** The module of rsync, or the bucket. */
  area?: string;
  /** The one that backupPlaces.check returned. Without it, or with another one, a place of SSH is not stored. */
  fingerprint?: string;
  /** Only for S3. Some flags of rclone, as people know them: --s3-storage-class, --s3-acl, --s3-server-side-encryption, --s3-sse-kms-key-id, --s3-force-path-style, --s3-requester-pays, --s3-chunk-size, --header and --header-upload. The panel does not run rclone. */
  flags?: string[];
  /** The key that backupPlaces.createKey returned. Only for a new place of SSH, or to change its key. */
  key?: string;
  /** It cannot change later, nor the module, the bucket and the folder: the copies are there. */
  kind: "ssh" | "rsync" | "folder" | "s3";
  name: string;
  /** The folder. In another server, one that does not start with / is inside of the one of the user. */
  path?: string;
  /** Without it, 22 for SSH and 873 for rsync. */
  port?: number;
  /** Only for S3. Without it, us-east-1. */
  region?: string;
  /** The password of rsync, or the secret one of the two keys of the storage. Without it, a place that exists keeps its own, if it is for the same address and user. */
  secret?: string;
  /** The only server that can use it. Zero is every server. A folder needs one. */
  server?: number;
  /** The user, or the public one of the two keys of the storage. */
  username?: string;
}

export interface BackupPlaceFound {
  /** The one of the other server. Only for SSH. */
  fingerprint: string;
  /** Always real since v1.1.0. */
  owners: "real" | "saved" | "lost";
}

export interface BackupPlaceKey {
  /** Its name, for the place. The panel keeps it for two hours. */
  key: string;
  /** What the other server needs in the file ~/.ssh/authorized_keys of the user. */
  line: string;
}

export interface BackupPlaceName {
  id: number;
  kind: "ssh" | "rsync" | "folder" | "s3";
  name: string;
  /** Always real since v1.1.0. */
  owners: "real" | "saved" | "lost";
}

export interface BackupProgress {
  /** The bytes that are ready. */
  done: number;
  /** From 0 to 100, or -1 when nobody knows. */
  percent: number;
  /** With stopped, the applications are stopped while it copies. With sending, the archive goes to its place, or comes from it. */
  phase: "preparing" | "copying" | "stopped" | "sending" | "finishing" | "restoring" | "deploying";
}

export interface BackupRestore {
  /** Lets the stack of a copy that somebody found in a place have access to the server. Whoever writes in that place could have changed its file. */
  allowHostAccess?: boolean;
  /** The stack to create again, with the file of the copy. It cannot exist. */
  stack?: string;
  /** The panel stops the containers that use them, and starts them again. */
  volumes?: BackupTarget[];
}

export interface BackupRun {
  action: "copy" | "restore";
  /** Zero when somebody deleted it, or when the copy is one that somebody found in a place. */
  backup: number;
  backupName: string;
  createdAt: string;
  /** What tar, rsync or the storage said. Only for who has the permission backups.manage, and for a protected one also host.access. */
  detail: string;
  finishedAt: string | null;
  /** Where the place has it: the folder of the backup, and the one of the copy. */
  folder: string;
  /** The stacks whose code is in Git: they are created again from there. */
  fromGit: string[];
  id: number;
  /** Whether a restoration ended in the middle. Its volumes have a part of the copy, and their applications stay stopped. */
  incomplete: boolean;
  /** Whether the place still has it. It can be restored when it also ended well. */
  kept: boolean;
  kind: "volumes" | "stack" | "server" | "panel";
  /** With search, somebody found it in the place. */
  origin: "person" | "schedule" | "search";
  /** Zero when somebody deleted it. */
  place: number;
  placeName: string;
  /** Why it failed. A copy that ended well can also have one, about what came after it. */
  problem: string;
  progress: BackupProgress | null;
  /** Whether it needs the permission host.access. */
  protected: boolean;
  /** The bytes of its archive, which is what it uses in its place. */
  sent: number;
  /** The bytes of the data. */
  size: number;
  /** The stack that a restoration creates again. */
  stack: string;
  /** The stacks that the copy can create again. */
  stacks: string[];
  startedAt: string | null;
  state: "waiting" | "running" | "done" | "failed" | "canceled";
  /** What a restoration writes. */
  targets: BackupTarget[];
  /** The email of who asked for it. */
  user: string;
  /** What the copy has. */
  volumes: BackupVolume[];
}

export interface BackupState {
  /** Whether the Docker of the server is not the one of the last copies, as when somebody brings the panel back in a new server. No copy runs until somebody says that the server has its data. */
  moved: boolean;
}

export interface BackupTarget {
  /** Another name for it. Without it, the copy takes the place of what the volume has. */
  as?: string;
  volume: string;
}

export interface BackupVolume {
  name: string;
  /** Whether only who has the permission host.access can restore it. */
  protected: boolean;
}

export interface BackupsFound {
  /** The ones that the panel did not know. They are in the history. */
  found: number;
}

export interface Certificate {
  createdAt: string;
  /** The domains of the server that use it. */
  domains: string[];
  endsAt: string;
  id: number;
  issuer: string;
  /** The domains that it is good for. */
  names: string[];
  startsAt: string;
  state: "valid" | "expired" | "unreadable";
  updatedAt: string;
}

export interface CertificateFiles {
  /** The certificate, and after it the ones of who signed it, in PEM. */
  chain: string;
  /** Its private key, in PEM and without a password. The panel encrypts it, and the API never returns it. */
  key: string;
}

export interface CodeChange {
  /** The hash of the code that these files change. The rest of its files stay. Without it, the code only has the files of the request. */
  base?: string;
  /** The files that are new or have another content. A request has up to 1 MiB: with more, use the answer of one as the base of the next one. */
  files?: CodeFile[];
  /** The files and the folders of the base that go away. */
  remove?: string[];
}

export interface CodeContent {
  /** Whether it is not a text, so the content is in base64. */
  base64: boolean;
  content: string;
  path: string;
}

export interface CodeFile {
  /** Whether the content is in base64. */
  base64?: boolean;
  /** Its text, or its bytes in base64. Without it, the file is empty. */
  content?: string;
  executable?: boolean;
  /** From the main folder. */
  path: string;
}

export interface Commit {
  at: string | null;
  author: string;
  hash: string;
  /** Its first line. */
  message: string;
}

export interface ContainerChange {
  id: string;
  /** Whether the change needed a new container, with another identifier. */
  recreated: boolean;
  /** What Docker said about the change, in English. */
  warnings: string[];
}

export interface ContainerConfig {
  /** Capabilities of the kernel to add. It needs the permission host.access. */
  capAdd?: string[];
  /** Capabilities of the kernel to take away. */
  capDrop?: string[];
  /** Without it, the one of the image. A user without the permission secrets.read does not receive it. */
  command?: string[];
  /** The limit of processors, as 1.5. Without it, there is none. */
  cpus?: number;
  /** It needs the permission host.access. */
  devices?: Device[];
  /** Without it, the one of the image. A user without the permission secrets.read does not receive it. */
  entrypoint?: string[];
  env?: EnvVar[];
  /** Shares the memory between processes of the server. It needs the permission host.access. */
  hostIpc?: boolean;
  /** Shares the processes of the server. It needs the permission host.access. */
  hostPid?: boolean;
  hostname?: string;
  /** It has to be in the engine. Pull it first. */
  image: string;
  /** Runs a small process first, which ends the ones that others leave behind. */
  init?: boolean;
  /** Keeps the input of the main process open. */
  interactive?: boolean;
  /** Their values are empty for a user without the permission secrets.read. */
  labels?: Record<string, string>;
  /** How many times on-failure tries. Without it, there is no limit. */
  maxRetries?: number;
  /** The limit of memory. Without it, there is none. */
  memoryBytes?: number;
  mounts?: Mount[];
  name: string;
  /** The names of the networks, the main one first. Without them, the default one of Docker. "host", which needs the permission host.access, "none" and "container:NAME" go alone. */
  networks?: string[];
  ports?: PortBinding[];
  /** It needs the permission host.access. */
  privileged?: boolean;
  /** The container can only write to its mounts. */
  readOnlyRootfs?: boolean;
  /** Without it, no. */
  restartPolicy?: "no" | "always" | "unless-stopped" | "on-failure";
  /** Gives the main process a terminal. */
  tty?: boolean;
  /** A name or a number, with a group after a colon if it needs one. */
  user?: string;
  workingDir?: string;
}

export interface ContainerDetail {
  /** Whether it deletes itself when it stops. */
  autoRemove: boolean;
  /** What a person decided about it. Changing the container starts from here. */
  config: ContainerConfig;
  createdAt: string;
  /** Why Docker could not start it, in English. It can have the command, so it is empty for a user without the permission secrets.read. */
  error: string;
  /** The code of the last time that it ended. */
  exitCode: number;
  /** Null when it never ended. */
  finishedAt: string | null;
  /** "starting", "healthy" or "unhealthy". Empty for a container without a health check. */
  health: string;
  /** The options that give it access to the server. With any of them, only a user with the permission host.access can change it, delete it or open a terminal in it. */
  hostAccess: string[];
  id: string;
  /** The environment variables that come from the image. */
  imageEnv: EnvVar[];
  imageId: string;
  /** Whether a stack of the panel has it. Then its configuration changes with the stack, and not by itself. */
  inStack: boolean;
  logDriver: string;
  mounts: ContainerMount[];
  name: string;
  networks: ContainerNetwork[];
  /** Whether the system ended it because it used too much memory. */
  outOfMemory: boolean;
  platform: string;
  /** The name of its pod. Only Podman has them. Then the panel only changes what does not need a new container. */
  pod: string;
  /** The ports that are published now. */
  ports: PublishedPort[];
  restartCount: number;
  /** Whether it is the container of the panel. The panel does not change that one. */
  self: boolean;
  service: string;
  /** The name of the stack that has the container, or nothing. */
  stack: string;
  /** Null when it never started. */
  startedAt: string | null;
  state: "created" | "running" | "paused" | "restarting" | "removing" | "exited" | "dead";
}

export interface ContainerLoad {
  /** 100 is one processor, so it can be more. */
  cpuPercent: number;
  id: string;
  memoryBytes: number;
}

export interface ContainerMount {
  driver: string;
  /** The name of the volume. */
  name: string;
  readOnly: boolean;
  /** The path of the server. */
  source: string;
  target: string;
  /** volume, bind, tmpfs or another one of Docker. */
  type: string;
}

export interface ContainerNetwork {
  /** The names that other containers of the network can use for it. */
  aliases: string[];
  gateway: string;
  id: string;
  /** Empty while the container does not run. */
  ipAddress: string;
  ipv6Address: string;
  macAddress: string;
  name: string;
}

export interface ContainerSummary {
  createdAt: string;
  /** "starting", "healthy" or "unhealthy". Empty for a container without a health check. */
  health: string;
  id: string;
  image: string;
  imageId: string;
  name: string;
  networks: string[];
  /** The name of its pod. Only Podman has them. */
  pod: string;
  ports: PublishedPort[];
  /** Whether it is the container of the panel. The panel does not change that one. */
  self: boolean;
  /** The service of that stack. */
  service: string;
  /** The name of the stack that has the container, or nothing. */
  stack: string;
  state: "created" | "running" | "paused" | "restarting" | "removing" | "exited" | "dead";
  /** What Docker says about the state, in English, as "Up 3 hours". */
  status: string;
}

export interface ContainerUsage {
  at: string;
  blockRead: number;
  blockWritten: number;
  /** 100 is one processor, so it can be more. */
  cpuPercent: number;
  /** The processors of the server. */
  cpus: number;
  memoryBytes: number;
  /** The limit of the container, or the memory of the server. */
  memoryLimit: number;
  networkReceived: number;
  networkSent: number;
  processes: number;
}

export interface ContainersUsage {
  /** The containers that run. One that just started is in the next sample. */
  containers: ContainerLoad[];
  /** The memory of the server. */
  memoryTotal: number;
}

export interface CreatedToken {
  /** What goes in the header Authorization, after Bearer. The panel does not show it again. */
  text: string;
  token: Token;
}

export interface Device {
  /** Without it, the same path. */
  containerPath?: string;
  hostPath: string;
  /** Some of r, w and m: read, write and create. Without it, all of them. */
  permissions?: string;
}

export interface DiskUsage {
  buildCache: ResourceUsage;
  containers: ResourceUsage;
  images: ResourceUsage;
  volumes: ResourceUsage;
}

export interface Domain {
  certificate: DomainCertificate;
  /** The certificate that somebody brought. Zero for the others. */
  certificateId: number;
  container: string;
  createdAt: string;
  host: string;
  id: number;
  kind: "service" | "container" | "panel" | "redirect";
  /** The one of the application, inside of its container. Zero for a domain of the panel and for a redirection. */
  port: number;
  /** Why the application does not answer. With not_allowed, it got access to the server after somebody without the permission host.access wrote the domain. */
  problem: "" | "missing" | "stopped" | "no_network" | "not_allowed";
  /** Whether it is the panel, or an application with access to the server. Then only who has the permission host.access can change it. */
  protected: boolean;
  /** The domain where it sends. */
  redirect: string;
  service: string;
  stack: string;
  tls: "automatic" | "own" | "internal" | "none";
  updatedAt: string;
}

export interface DomainCertificate {
  /** What the authority said. */
  detail: string;
  endsAt: string | null;
  issuer: string;
  /** Why the authority did not sign it, when the state is failed. */
  refused: "" | "dns" | "connection" | "answer" | "limit" | "caa" | "name" | "unreachable" | "other";
  /** With failed, the proxy tries again. Unreadable is one that somebody brought, after the panel lost its key. Unknown is when the proxy is off, or does not answer. */
  state: "none" | "valid" | "expired" | "pending" | "failed" | "unreadable" | "unknown";
}

export interface DomainFields {
  /** Only for own. */
  certificateId?: number;
  container?: string;
  /** A name with ASCII letters. One with others goes in its form with xn--. A name as *.example.com needs a certificate of yours. */
  host: string;
  /** A service of a stack, a container, the panel itself, or only a redirection to another domain. */
  kind: "service" | "container" | "panel" | "redirect";
  /** The port where the application listens, inside of its container. It does not need to be published. */
  port?: number;
  redirect?: string;
  service?: string;
  stack?: string;
  /** Automatic asks Let's Encrypt for it. Internal is signed by the proxy itself, and the browsers warn about it. None is only HTTP. */
  tls: "automatic" | "own" | "internal" | "none";
}

export interface EmailChange {
  currentPassword: string;
  /** The address to log in with from now on. */
  email: string;
}

export interface EngineChoice {
  engine: "docker" | "podman";
  /** The one of what the script says. Without it, it is English. */
  language?: "en" | "es";
}

export interface EngineComponent {
  name: string;
  version: string;
}

export interface EngineEvent {
  /** What happened: create, start, die, pull, destroy... The action of an exec comes without its command, which can hold a secret. */
  action: string;
  at: string;
  /** The exit code of a container that stopped. Empty for the rest. */
  exitCode: string;
  id: string;
  /** The image of a container. Empty for the rest. */
  image: string;
  /** Empty when it has no name. */
  name: string;
  /** What it happened to: container, image, volume, network... */
  type: string;
}

export interface EngineInfo {
  apiVersion: string;
  architecture: string;
  cgroupDriver: string;
  cgroupVersion: string;
  components: EngineComponent[];
  cpus: number;
  defaultRuntime: string;
  engine: "docker" | "podman";
  experimental: boolean;
  firewallBackend: string;
  id: string;
  kernelVersion: string;
  liveRestore: boolean;
  loggingDriver: string;
  memoryBytes: number;
  minApiVersion: string;
  /** The name of the host. */
  name: string;
  operatingSystem: string;
  osType: string;
  rootDir: string;
  /** Whether the engine runs as a user that is not root. */
  rootless: boolean;
  runtimes: string[];
  securityOptions: string[];
  storageDriver: string;
  version: string;
  /** What Docker reports about its own configuration. */
  warnings: string[];
}

export interface EngineInstallation {
  /** The end of what the script says. */
  detail: string;
  engine: "docker" | "podman";
  /** Why it ended without an engine. "needs_root": the user of SSH is not root, and sudo asks for a password. "lost": the connection ended in the middle, and it can go on there. "failed": the script stopped. */
  problem: "" | "needs_root" | "lost" | "failed";
  running: boolean;
  startedAt: string;
}

export interface EnvVar {
  name: string;
  /** Null when the role of the user does not let it see the values. It is required to create or change a container. */
  value: string | null;
}

export interface FieldError {
  /** A stable identifier of what is wrong, as "required" or "too_long". */
  code: string;
  /** An explanation in English. */
  detail?: string;
  /** The name of the parameter, or the path of the field in the body. */
  field: string;
}

export interface GitAccount {
  address: string;
  createdAt: string;
  id: number;
  kind: "github" | "gitlab" | "gitea";
  /** Whose the token is. Empty for an account without one, which only sees what is public. The API never returns the token. */
  login: string;
  name: string;
  /** Whether the panel cannot read the stored token, as after losing its key. Then it has to be written again. */
  unreadable: boolean;
  updatedAt: string;
}

export interface GitAccountChoice {
  address: string;
  id: number;
  kind: "github" | "gitlab" | "gitea";
  name: string;
}

export interface GitAccountUpdate {
  name?: string;
  token?: string;
}

export interface Health {
  /** Always "ok". A panel that does not work answers with a problem. */
  status: "ok";
}

export interface HealthCheck {
  /** The status of the last answer, or zero. */
  answered: number;
  /** Accepts a certificate that nobody signed. */
  anyCertificate?: boolean;
  /** When the certificate of the page ends. */
  certificateAt: string | null;
  /** Since when it is in this state. */
  changedAt: string | null;
  checkedAt: string | null;
  /** The percentage of the visits of the last day that went well. */
  day: number | null;
  enabled: boolean;
  /** The minutes between two visits. */
  every: number;
  id: number;
  /** A page, or a port that accepts connections. */
  kind: "http" | "tcp";
  /** The same for the last 30 days. */
  month: number | null;
  name: string;
  /** Its address is of a private network, and an administrator let the panel visit it. */
  private: boolean;
  /** Why the last visit failed, or empty: name, timeout, certificate, connection, status, text, redirect, forbidden_address or private_address. */
  problem: string;
  /** Empty before the first visits. */
  state: "" | "up" | "down";
  /** The status that the page has to have. Without it, any one from 200 to 299. */
  status?: number;
  /** The address of a page, or a name and a port as db.example.com:5432. One of a private network needs the permission host.access. */
  target: string;
  /** A text that the page has to have, in its first MiB. */
  text?: string;
  /** The seconds that it has to answer. */
  timeout: number;
  /** The milliseconds of the last visit. */
  took: number;
  /** How many times in a row it fails before there is an alert. */
  tries: number;
}

export interface HealthCheckDraft {
  /** Accepts a certificate that nobody signed. */
  anyCertificate?: boolean;
  enabled: boolean;
  /** The minutes between two visits. */
  every: number;
  /** The health check that somebody changes, or zero for a new one. */
  id?: number;
  /** A page, or a port that accepts connections. */
  kind: "http" | "tcp";
  name: string;
  /** The status that the page has to have. Without it, any one from 200 to 299. */
  status?: number;
  /** The address of a page, or a name and a port as db.example.com:5432. One of a private network needs the permission host.access. */
  target: string;
  /** A text that the page has to have, in its first MiB. */
  text?: string;
  /** The seconds that it has to answer. */
  timeout: number;
  /** How many times in a row it fails before there is an alert. */
  tries: number;
}

export interface HealthCheckFields {
  /** Accepts a certificate that nobody signed. */
  anyCertificate?: boolean;
  enabled: boolean;
  /** The minutes between two visits. */
  every: number;
  /** A page, or a port that accepts connections. */
  kind: "http" | "tcp";
  name: string;
  /** The status that the page has to have. Without it, any one from 200 to 299. */
  status?: number;
  /** The address of a page, or a name and a port as db.example.com:5432. One of a private network needs the permission host.access. */
  target: string;
  /** A text that the page has to have, in its first MiB. */
  text?: string;
  /** The seconds that it has to answer. */
  timeout: number;
  /** How many times in a row it fails before there is an alert. */
  tries: number;
}

export interface HealthHistory {
  from: string;
  /** From the oldest. There were no visits in what is missing. */
  points: HealthHistoryPoint[];
  /** The seconds of each point. */
  step: number;
  to: string;
}

export interface HealthHistoryPoint {
  at: string;
  good: number;
  /** The average milliseconds of the good ones. */
  took: number;
  total: number;
}

export interface HealthVisit {
  certificateAt: string | null;
  /** Empty when it went well. */
  problem: string;
  /** The status of the answer, or zero. */
  status: number;
  /** Milliseconds. */
  took: number;
}

export interface HostCPU {
  cores: number;
  /** From 0 to 100, for all the processors together. */
  percent: number;
}

export interface HostLoad {
  fifteen: number;
  five: number;
  one: number;
}

export interface HostMemory {
  available: number;
  swapTotal: number;
  swapUsed: number;
  total: number;
  /** What programs hold and the system cannot give to others. */
  used: number;
}

export interface HostSample {
  at: string;
  /** Null in the first sample, and where the system does not report it. */
  cpu: HostCPU | null;
  /** Null where the system does not report it. */
  load: HostLoad | null;
  /** Null where the system does not report it. */
  memory: HostMemory | null;
  /** Null where the system does not report it. */
  storage: HostStorage | null;
  /** Zero when it is unknown. */
  uptimeSeconds: number;
}

export interface HostStorage {
  available: number;
  total: number;
  used: number;
}

export interface ImageDetail {
  author: string;
  /** Empty for a user without the permission secrets.read. */
  command: string[];
  createdAt: string;
  digests: string[];
  /** Empty for a user without the permission secrets.read. */
  entrypoint: string[];
  /** Their values are null for a user without the permission secrets.read. */
  env: EnvVar[];
  id: string;
  /** Their values are empty for a user without the permission secrets.read. */
  labels: Record<string, string>;
  /** From the newest one. It is empty for a user without the permission secrets.read, because the commands can have the values of the environment. */
  layers: ImageLayer[];
  /** As "linux/amd64". */
  platform: string;
  /** The ports that it says that it uses, as "80/tcp". */
  ports: string[];
  /** In bytes. */
  size: number;
  tags: string[];
  /** The names of the containers that use it. */
  usedBy: string[];
  user: string;
  /** The paths where it keeps data. */
  volumes: string[];
  workingDir: string;
}

export interface ImageLayer {
  /** What made the layer. */
  command: string;
  createdAt: string;
  /** In bytes. */
  size: number;
}

export interface ImageRemoval {
  /** Whether the image itself is gone. It stays while it has other names. */
  deleted: boolean;
  /** The names that Docker does not have anymore. */
  untagged: string[];
}

export interface ImageSummary {
  createdAt: string;
  /** Its names in the registries, with the digest. */
  digests: string[];
  id: string;
  /** In bytes. */
  size: number;
  /** Its names. An image without any is one that a newer one replaced. */
  tags: string[];
  /** The names of the containers that use it. */
  usedBy: string[];
}

export interface ImageTag {
  /** With a tag after a colon. Without one, it is latest. */
  name: string;
}

export interface ImageUpdate {
  /** Null until the first check. */
  checkedAt: string | null;
  /** The ones that use the name. */
  containers: ImageUser[];
  /** Whether the server has the newest one. Then its containers only have to be created again. */
  downloaded: boolean;
  /** The name with its tag, as nginx:latest. */
  image: string;
  /** The image of the server that has the name now. Empty when none has it. */
  imageId: string;
  /** Why the last check failed, or empty. The state is the one of the last check that worked. "unsupported" is for what the engine cannot ask. */
  problem: "" | "not_found" | "denied" | "unsupported" | "failed";
  /** "outdated" when the registry has another image with the name, and the server or one of its containers uses the one of before. "waiting" until the first check. */
  state: "current" | "outdated" | "unknown" | "waiting";
}

export interface ImageUser {
  id: string;
  name: string;
  /** Whether the registry has a newer image than the one of the container. */
  outdated: boolean;
  /** Whether it is the container of the panel. The panel does not change that one. */
  self: boolean;
  service: string;
  /** The name of the stack that has the container, or nothing. */
  stack: string;
}

export interface LogBatch {
  lines: LogLine[];
}

export interface LogLine {
  at: string;
  stream: "stdout" | "stderr";
  /** It can have the codes that terminals use for colors. */
  text: string;
}

export interface LoginRequest {
  /** For a user with a second factor: the code of the application, or one to recover the access. */
  code?: string;
  email: string;
  password: string;
}

export interface Mount {
  readOnly?: boolean;
  /** The name of the volume, or the path of the server. A tmpfs has none. */
  source?: string;
  /** The path inside the container. */
  target: string;
  /** "bind" is a path of the server, and it needs the permission host.access. */
  type: "volume" | "bind" | "tmpfs";
}

export interface NetworkConnection {
  /** More names for it in the network. */
  aliases?: string[];
  /** The identifier or the name of the container. */
  container: string;
  /** A fixed address. The network needs a range that somebody chose. */
  ipv4Address?: string;
  ipv6Address?: string;
}

export interface NetworkDetail {
  attachable: boolean;
  createdAt: string;
  driver: string;
  id: string;
  /** Whether its containers have no way out of the server. */
  internal: boolean;
  ipv6: boolean;
  /** Their values are empty for a user without the permission secrets.read. */
  labels: Record<string, string>;
  /** The containers that run in it, with their addresses. */
  members: NetworkMember[];
  name: string;
  /** The options of its driver. For a user without the permission secrets.read, only the ones of Docker have their values. */
  options: Record<string, string>;
  /** Whether Docker created it by itself. Nobody can delete it. */
  predefined: boolean;
  scope: string;
  /** The name of the stack that has the network, or nothing. */
  stack: string;
  subnets: Subnet[];
  /** The names of the containers that are in it. */
  usedBy: string[];
}

export interface NetworkMember {
  id: string;
  ipv4Address: string;
  ipv6Address: string;
  macAddress: string;
  name: string;
  /** Whether it is the container of the panel. */
  self: boolean;
}

export interface NetworkSummary {
  createdAt: string;
  driver: string;
  id: string;
  /** Whether its containers have no way out of the server. */
  internal: boolean;
  ipv6: boolean;
  name: string;
  /** Whether Docker created it by itself. Nobody can delete it. */
  predefined: boolean;
  scope: string;
  /** The name of the stack that has the network, or nothing. */
  stack: string;
  subnets: Subnet[];
  /** The names of the containers that are in it. */
  usedBy: string[];
}

export interface NewAccessToken {
  /** How long it works. Zero, or nothing, is a token that does not end. */
  days?: number;
  name: string;
  /** Lets it restart a whole server too. Only an administrator gives it, to one with the scope "operator". */
  restart?: boolean;
  /** "sandboxes" only opens sandboxes and works in them, "viewer" only sees, "operator" does what an operator can, and "all" everything that the user can. */
  scope: "sandboxes" | "viewer" | "operator" | "all";
  /** The only server that it reaches. Without it, every one of the user. */
  server?: number;
}

export interface NewGitAccount {
  /** Without it, the public server of the kind: github.com, gitlab.com or codeberg.org. */
  address?: string;
  /** Forgejo is the same as Gitea. */
  kind: "github" | "gitlab" | "gitea";
  name: string;
  /** An access token of the server. One that can only read the repositories is enough. With the permission over the webhooks, the panel creates them by itself. */
  token?: string;
}

export interface NewNetwork {
  /** Without it, bridge. The others put the containers in the network of the server, and need the permission host.access. */
  driver?: "bridge" | "macvlan" | "ipvlan";
  /** Leaves its containers without a way out of the server. */
  internal?: boolean;
  ipv6?: boolean;
  labels?: Record<string, string>;
  name: string;
  /** The network card of the server, for macvlan and ipvlan. */
  parent?: string;
  /** Without them, Docker chooses one that the server does not use. Choosing one needs the permission host.access, because the server sends to the network what it had for those addresses. */
  subnets?: Subnet[];
}

export interface NewPassword {
  /** 12 to 128 characters. */
  password: string;
}

export interface NewRegistry {
  /** A host, with its port if it has one. An image uses the registry when its name starts with this address. Docker Hub is docker.io. */
  address: string;
  name: string;
  /** The password or an access token. A token that can only read is the best choice. */
  password?: string;
  /** The only server that uses it. Zero, or nothing, is every server. An address as localhost is another registry on each server, so it needs one. */
  server?: number;
  /** Without it, the registry has no credentials. */
  username?: string;
}

export interface NewSandbox {
  /** How many processors it can use. Without it, one. */
  cpus?: number;
  env?: EnvVar[];
  /** Another image, which needs the permission "resources.write" too. It needs the programs sh, sleep and timeout. */
  image?: string;
  /** Whether it reaches other computers. It also reaches the ones of the network of the server, and what the server publishes. Without it, it has no network. */
  internet?: boolean;
  /** Its memory, in bytes, from 64 MiB. Without it, 512 MiB. */
  memory?: number;
  /** How long it lives. After them, it is deleted with everything that it has. Without it, 30. */
  minutes?: number;
  /** Without it, the panel chooses one. */
  name?: string;
  /** A port of the sandbox that the server publishes in one of its own that is free. It needs internet, and the permission "resources.write" too. */
  port?: number;
  /** Whether everybody that reaches the server reaches the port. Without it, only the server itself does. */
  public?: boolean;
  /** One of the runtimes of the options. */
  runtime?: string;
  /** One of the templates of the options. It is not needed with an image. */
  template?: string;
}

export interface NewServer {
  /** How the panel enters. Without it, it is with the password when there is one, and with the key of the panel when there is none. */
  access?: "key" | "password";
  /** A name or an IP address. */
  address: string;
  /** The engine that the panel uses there. Without it, it is the first one that the panel can use. */
  engine?: "docker" | "podman";
  /** The one that the server has to have, as servers.check returned it. Without it, any is good. */
  fingerprint?: string;
  name: string;
  /** The one of the user of SSH. The panel stores it encrypted, and nothing returns it. */
  password?: string;
  port: number;
  tags?: string[];
  /** The user of SSH. For Docker, it is root or one of the group docker. For Podman, the containers are the ones of this user. */
  username: string;
}

export interface NewSession {
  /** The second half of the session, next to the cookie. Each request sends it in the header OpenDeploy-Session-Key. */
  key: string;
  session: Session;
}

export interface NewStack {
  /** Accepts that the stack has access to the server because of a file that whoever asks did not send: the one of a repository, or the one of another release. Otherwise the answer has the code stack.needs_approval, unless it is the file that works now. For the file of a repository, the request also has to say its commit. */
  acceptAccess?: boolean;
  /** The whole hash of the commit to deploy. Without it, the last one of the branch. */
  commit?: string;
  /** A Compose file. The panel says which fields it does not support. Only a stack whose file is in its repository can leave it out. */
  file?: string;
  /** Accepts that a project of Docker Compose has this name. The stack takes its containers, its networks and its volumes. The services that the file does not have are deleted. */
  import?: boolean;
  name: string;
  /** The project where the stack goes. It does not change the name: start it with the prefix of the project, so that another project can have the same program. */
  project?: number;
  /** Downloads the images again, also the ones that the server has. Somebody else may have given their names to another image. */
  pull?: boolean;
  /** Where the code is, for the services with build. Without it, a stack that has a repository keeps it. */
  repository?: StackRepositoryChoice;
  /** As in a .env file. They take the place of ${NAME} in the file. */
  variables?: string;
}

export interface NewUser {
  /** Whether it can do everything, on every server. */
  admin?: boolean;
  displayName?: string;
  email: string;
  /** 12 to 128 characters. */
  password: string;
  /** The role on each server of who is not an administrator. */
  roles?: ServerRole[];
}

export interface NewVolume {
  /** Without it, local. */
  driver?: string;
  labels?: Record<string, string>;
  name: string;
  /** The options of the driver. They need the permission host.access, except the ones that are known to be of memory or of a folder of another server. */
  options?: Record<string, string>;
}

export interface NotificationChannel {
  allServers: boolean;
  /** What the other side said. */
  detail: string;
  enabled: boolean;
  failedAt: string | null;
  hasSecret: boolean;
  id: number;
  /** It cannot change later. */
  kind: "email" | "telegram" | "webhook";
  /** The alerts that it receives, as in alerts/rules. Empty is all of them. */
  kinds: string[];
  /** The one of the messages. */
  language: "en" | "es";
  name: string;
  /** Why the last message did not go out, or empty. */
  problem: string;
  /** When the last message went out. */
  sentAt: string | null;
  /** The servers that it is about, when they are not all. */
  servers: number[];
  settings: NotificationSettings;
  /** How many messages wait. The panel tries them for one day. */
  waiting: number;
}

export interface NotificationChannelDraft {
  allServers: boolean;
  enabled: boolean;
  /** It cannot change later. */
  kind: "email" | "telegram" | "webhook";
  /** The alerts that it receives, as in alerts/rules. Empty is all of them. */
  kinds: string[];
  /** The one of the messages. */
  language: "en" | "es";
  name: string;
  /** The password of the email, the token of the bot, or the key of the signature. Without it, the way to notify keeps the one that it has, if it still goes to the same place. The API never returns it. */
  secret?: string;
  /** The servers that it is about, when they are not all. */
  servers: number[];
  settings: NotificationSettings;
}

export interface NotificationSettings {
  /** The number of a chat of Telegram, or the name of a channel as @alerts. */
  chat?: string;
  /** How people know the chat. */
  chatTitle?: string;
  from?: string;
  /** The server of email. */
  host?: string;
  port?: number;
  /** tls is encrypted from the start, and starttls after saying hello. A user and a password need one of them. */
  security?: "" | "tls" | "starttls" | "none";
  /** The webhook has a signature with the secret. */
  signed?: boolean;
  to?: string[];
  /** Where the webhook goes. */
  url?: string;
  username?: string;
  /** The users of the panel that receive it, besides the addresses. Whoever cannot log in, or has no role on the server of an alert, does not receive it. */
  users?: number[];
}

export interface NotificationTest {
  allServers: boolean;
  enabled: boolean;
  /** The one that somebody changes, or zero for a new one. */
  id?: number;
  /** It cannot change later. */
  kind: "email" | "telegram" | "webhook";
  /** The alerts that it receives, as in alerts/rules. Empty is all of them. */
  kinds: string[];
  /** The one of the messages. */
  language: "en" | "es";
  name: string;
  /** The password of the email, the token of the bot, or the key of the signature. Without it, the way to notify keeps the one that it has, if it still goes to the same place. The API never returns it. */
  secret?: string;
  /** The servers that it is about, when they are not all. */
  servers: number[];
  settings: NotificationSettings;
}

export interface Overview {
  /** The last sample of the server. */
  host: HostSample;
  /** Null when Docker does not answer. */
  resources: ResourceCounts | null;
}

export interface PanelUpdate {
  /** Updates it also while the panel changes something on its server, which is left in the middle. */
  force?: boolean;
  /** The language of what the script says when something fails. Without it, English. */
  language?: "en" | "es";
  /** A version after the one that runs. */
  version: string;
}

export interface PanelUpdateFailure {
  at: string;
  /** The end of what the script that installs the panel said. */
  detail: string;
  version: string;
}

export interface PanelVersion {
  /** Whether nobody answered the last time. */
  checkFailed: boolean;
  /** When the panel asked for the last one. Null when it did not yet. */
  checkedAt: string | null;
  /** The last update, when it did not work. Null when there is nothing to say. */
  failure: PanelUpdateFailure | null;
  /** The last one of the project, or empty when nobody knows it yet. */
  latest: string;
  /** Whether the last one is after the one that runs. */
  newer: boolean;
  /** Whether the panel can update itself. It is false when the script of the project did not install it. */
  updates: boolean;
  /** The version that is taking the place of this one, or empty. */
  updating: string;
  /** The one that runs. It is dev for a build that is not a release. */
  version: string;
}

export interface PasswordChange {
  currentPassword: string;
  /** 12 to 128 characters. */
  newPassword: string;
}

export interface Pod {
  /** Without the one of Podman itself, which holds what the others share. */
  containers: PodContainer[];
  createdAt: string;
  id: string;
  name: string;
  networks: string[];
  /** The ones that its containers share. */
  ports: PublishedPort[];
  /** Whether the container of the panel is in it. The panel does not change that one. */
  self: boolean;
  /** "degraded" says that only some of its containers run. */
  state: "created" | "running" | "degraded" | "paused" | "stopped" | "exited" | "error";
}

export interface PodContainer {
  id: string;
  name: string;
  /** As in the list of the containers. */
  state: string;
}

export interface Port {
  /** The address of the server that receives the connections. It is empty for all of them. */
  address: string;
  /** The names of the containers that cannot run at the same time as this one, because they ask for the same port. Only the first 20. */
  clashesWith: string[];
  /** The name of the container. */
  container: string;
  containerId: string;
  containerPort: number;
  port: number;
  protocol: string;
  /** Whether it is the container of the panel. */
  self: boolean;
  service: string;
  /** The name of the stack that has the container, or nothing. */
  stack: string;
  /** A reserved one is of a container that does not run, and that needs it to start. */
  state: "in_use" | "reserved";
}

export interface PortBinding {
  containerPort: number;
  /** An address of the server. Without it, every address. */
  hostIp?: string;
  /** Without it, Docker chooses one. */
  hostPort?: number;
  /** Without it, tcp. */
  protocol?: "tcp" | "udp" | "sctp";
}

export interface Problem {
  /** A stable identifier of the error. Clients use it to translate the message. */
  code: string;
  /** An explanation in English. */
  detail?: string;
  /** The fields of the request that are not valid. */
  errors?: FieldError[];
  /** The identifier of the request in the log of the server. */
  requestId?: string;
  /** The HTTP status. */
  status: number;
  /** The name of the HTTP status. */
  title: string;
  /** Always "about:blank". The code identifies the error. */
  type: string;
}

export interface Project {
  /** The names of its containers that are of no stack. One that somebody deleted outside of the panel stays here. */
  containers: string[];
  createdAt: string;
  description: string;
  id: number;
  name: string;
  /** The name of the network that the panel created for it. It is empty for a project of before v1.1.0, and for one that was created while Docker did not answer. */
  network: string;
  /** What the names of its new stacks and containers start with, before a hyphen, so that two projects can have the same program. The interface writes it. A client of the API sends the whole name. */
  prefix: string;
  /** The names of its stacks. Their containers are in the project with them. */
  stacks: string[];
  updatedAt: string;
}

export interface ProjectFields {
  description?: string;
  name: string;
}

export interface Proxy {
  /** The address of the server where it listens. Empty is all of them. */
  address: string;
  /** Who signs the automatic certificates. Empty is Let's Encrypt. */
  authority: string;
  /** The certificate that proves who the authority is, in PEM. Empty when everybody knows it. */
  authorityRoot: string;
  httpPort: number;
  httpsPort: number;
  /** Without it, the domains do not work. The other fields are empty. */
  on: boolean;
  /** Whether this server is the one of the panel, so the panel can have a domain here. */
  panel: boolean;
  /** Why it is not as it has to be, or nothing. */
  problem: ProxyProblem | null;
  /** The state of its container, or empty when there is none. */
  state: string;
  version: string;
}

export interface ProxyProblem {
  code: string;
  detail: string;
}

export interface ProxySettings {
  address?: string;
  /** The directory of another authority that speaks ACME. Without it, Let's Encrypt. */
  authority?: string;
  /** Its root certificate, in PEM, when the usual ones do not include it. */
  authorityRoot?: string;
  /** Without it, 80. Let's Encrypt enters by the ports 80 or 443, so with others something has to send those here. */
  httpPort?: number;
  /** Without it, 443. */
  httpsPort?: number;
}

export interface PruneReport {
  buildCache: number;
  containers: number;
  images: number;
  networks: number;
  /** In bytes. */
  spaceReclaimed: number;
  volumes: number;
}

export interface PruneRequest {
  /** The cache of the image builds. */
  buildCache?: boolean;
  /** The stopped containers. */
  containers?: boolean;
  /** "dangling" deletes the images without a name that nothing uses, and "unused" every image that no container uses. */
  images?: "dangling" | "unused";
  /** The networks that no container uses. */
  networks?: boolean;
  /** The volumes that no container uses, with their data. */
  volumes?: boolean;
}

export interface PublishedPort {
  containerPort: number;
  /** Empty means every address of the server. */
  hostIp: string;
  /** Zero means that the port is not published on the server. */
  hostPort: number;
  /** tcp, udp or sctp. */
  protocol: string;
}

export interface PullProgress {
  /** The bytes that are done in this step. Zero when it does not say. */
  current: number;
  layer: string;
  step: "waiting" | "downloading" | "verifying" | "extracting" | "done";
  /** The bytes of this step. Zero when it does not say. */
  total: number;
}

export interface PullRequest {
  /** Without a tag, it is the tag latest. Without a registry, it is Docker Hub. */
  image: string;
}

export interface RecoveryCodes {
  /** Each one works once. The panel does not show them again. */
  codes: string[];
}

export interface Registry {
  /** A host, with its port if it has one. Docker Hub is docker.io. */
  address: string;
  createdAt: string;
  id: number;
  name: string;
  /** The only server that uses it, or zero when all of them do. */
  server: number;
  /** Whether the panel cannot read the stored password, as after losing its key. Then it has to be written again. */
  unreadable: boolean;
  updatedAt: string;
  /** Empty for a registry without credentials. The API never returns the password. */
  username: string;
}

export interface RegistryCheck {
  address: string;
  /** A stored registry. Without a password in the request, its own one is tried, if the address is the same. */
  id?: number;
  password?: string;
  /** The server that tries it. Zero, or nothing, is the one of the panel. */
  server?: number;
  username?: string;
}

export interface RegistryUpdate {
  /** Another address needs the password again. */
  address?: string;
  name?: string;
  /** An empty one is the same as leaving it out. */
  password?: string;
  /** Zero is every server. */
  server?: number;
  /** An empty one deletes the credentials. */
  username?: string;
}

export interface Repository {
  /** Whether nobody can push to it anymore. */
  archived: boolean;
  /** The main one. Empty for a repository without a commit. */
  branch: string;
  changedAt: string | null;
  /** It can be empty. */
  description: string;
  path: string;
  private: boolean;
}

export interface RepositoryLook {
  /** The one of its server. */
  address: string;
  branch: string;
  /** The ones that can build it without a Dockerfile, by the names of its files, with the best one first: railpack and heroku. They are for the builder of the repository of a stack. Empty when the panel recognizes nothing. */
  builders: string[];
  /** The last one of the branch. */
  commit: Commit;
  /** The name of its Compose file. Empty when it has none. */
  compose: string;
  dockerfile: boolean;
  /** The ones that are inside of the folder. */
  folders: string[];
  kind: "github" | "gitlab" | "gitea";
  /** What the application is written in, by its files. Empty when the panel does not recognize it. */
  language: "" | "go" | "python" | "ruby" | "php" | "java" | "scala" | "node" | "dotnet";
  /** The ones that its Dockerfile exposes. */
  ports: number[];
  /** Its path. */
  repository: string;
}

export interface RepositoryQuestion {
  /** An account of Git. Zero, or nothing, is a public repository. */
  account?: number;
  /** Without it, the main one. */
  branch?: string;
  /** Where the application is, when it is not in the main folder. */
  folder?: string;
  /** The path of one of the account, or the address of a public one, as https://github.com/Open-Layer/OpenDeploy. */
  repository: string;
}

export interface ResourceCounts {
  containers: number;
  containersPaused: number;
  containersRunning: number;
  containersStopped: number;
  images: number;
  networks: number;
  volumes: number;
}

export interface ResourceUsage {
  /** How many are in use. */
  active: number;
  count: number;
  /** What deleting the unused ones would free. */
  reclaimable: number;
  size: number;
}

export interface RoleInfo {
  name: "admin" | "operator" | "viewer";
  permissions: string[];
}

export interface Sandbox {
  /** The name of its container. */
  container: string;
  cpus: number;
  createdAt: string;
  endsAt: string;
  /** The port of the server where it is. */
  hostPort: number;
  image: string;
  internet: boolean;
  memory: number;
  /** Whether the user of the request opened it. */
  mine: boolean;
  name: string;
  /** The port of the sandbox that is published, or zero. */
  port: number;
  public: boolean;
  /** Empty for the usual one. */
  runtime: string;
}

export interface SandboxCommand {
  /** For sh, as root of the sandbox, in /workspace. What it leaves running in the background goes on. */
  command: string;
  /** What the command reads. */
  input?: string;
  /** How long it can take. Without it, 60. */
  seconds?: number;
}

export interface SandboxContent {
  /** Whether it is not a text, so the content is in base64. */
  base64: boolean;
  content: string;
  path: string;
}

export interface SandboxFile {
  /** Whether the content is in base64. */
  base64?: boolean;
  /** Its text, or its bytes in base64. Without it, the file is empty. */
  content?: string;
  executable?: boolean;
  /** From /workspace, unless it starts with /. */
  path: string;
}

export interface SandboxFiles {
  files: SandboxFile[];
}

export interface SandboxOptions {
  /** The processors of the server. */
  cpus: number;
  /** How many sandboxes can run at once on the server. */
  limit: number;
  /** The memory of the server, in bytes. */
  memory: number;
  /** The runtimes of the engine that keep a sandbox further from the kernel of the server, as gVisor. Usually there is none. */
  runtimes: string[];
  templates: SandboxTemplate[];
}

export interface SandboxOutput {
  /** Whether one of the two is not complete. */
  cut: boolean;
  /** Zero when it went well. */
  exitCode: number;
  /** How long it took. */
  seconds: number;
  stderr: string;
  /** Up to 128 KiB. Of a longer one, the start and the end. */
  stdout: string;
  /** Whether it did not end in its time, and the sandbox ended it. */
  timedOut: boolean;
}

export interface SandboxTemplate {
  id: string;
  image: string;
  name: string;
}

export interface SecondFactor {
  /** How many codes to recover the access are left. */
  codes: number;
  enabled: boolean;
}

export interface SecondFactorConfirm {
  code: string;
}

export interface SecondFactorPairing {
  /** What the QR code has, as an address otpauth. */
  address: string;
  /** For whoever writes it by hand in the application. */
  secret: string;
}

export interface SecondFactorProof {
  /** The one of the application, or one to recover the access. */
  code: string;
  /** The current password of the user. */
  password: string;
}

export interface SecondFactorStart {
  /** The current password of the user. */
  password: string;
}

export interface Server {
  /** A name or an IP address. Empty for the server of the panel. */
  address: string;
  /** Null for the server of the panel, and for who cannot manage the servers. */
  connection: ServerConnection | null;
  /** What runs its containers. Empty when the server has none, or nobody knows it yet. */
  engine: "" | "docker" | "podman";
  /** What the panel found the last time that it looked for its engine. "denied": the user cannot use Docker. "stopped": it is installed, and does not run. "missing": there is no Docker and no Podman. "blocked": SSH does not let the panel reach its socket. */
  engineState: "ready" | "denied" | "stopped" | "missing" | "blocked" | "unknown";
  id: number;
  /** Whether it is the server of the panel, which is always there. */
  local: boolean;
  /** Empty for the server of the panel until somebody names it. */
  name: string;
  /** What the user of the session can do on this server. */
  permissions: string[];
  /** Why it is not connected. With "refused", "refused_password" and "changed" the panel does not try again until somebody asks for it. */
  problem: "" | "unreachable" | "not_ssh" | "refused" | "refused_password" | "changed" | "lost";
  /** Whether the engine runs as a user that is not root. */
  rootless: boolean;
  /** When it connected, or when it stopped being connected. */
  since: string;
  state: "connecting" | "connected" | "disconnected";
  /** What the server says that it is. It can be empty. */
  system: string;
  tags: string[];
}

export interface ServerCheck {
  /** The engine that the panel would use there. Empty when there is none. */
  engine: "" | "docker" | "podman";
  /** How the engine is. */
  engineState: "ready" | "denied" | "stopped" | "missing" | "blocked" | "unknown";
  /** Empty when the engine does not answer. */
  engineVersion: string;
  /** The engines that the panel can use there: "docker", "podman" or the two. */
  engines: string[];
  fingerprint: string;
  /** The engines that servers.installEngine can install there, when it has none. */
  installable: string[];
  /** Whether the engine runs as a user that is not root. */
  rootless: boolean;
  system: string;
}

export interface ServerConnection {
  /** Whether the panel enters with its own key, or with the password of the user. Nothing returns the password. */
  access: "key" | "password";
  /** The one of the key of the server, as ssh-keygen shows it. */
  fingerprint: string;
  /** The engines that servers.installEngine can install there: "docker", "podman" or the two. Empty when the server has one, or when the panel does not know its system. */
  installable: string[];
  /** The installation of its engine that is running, or that did not work. Null when there is none. */
  installation: EngineInstallation | null;
  port: number;
  /** The user of SSH. */
  username: string;
}

export interface ServerCounts {
  containers: number;
  /** The ones that restart again and again, that Docker could not delete, or whose health check fails. */
  problems: number;
  running: number;
}

export interface ServerFingerprint {
  fingerprint: string;
}

export interface ServerOverview {
  /** Null when its Docker does not answer. */
  counts: ServerCounts | null;
  /** The last sample of the server. Its values are null while it is not connected. */
  host: HostSample;
  server: Server;
}

export interface ServerRole {
  role: "operator" | "viewer";
  server: number;
}

export interface ServerTarget {
  /** How to enter. Without it, it is with the password when there is one, and with the key of the panel when there is none. */
  access?: "key" | "password";
  /** A name or an IP address. */
  address: string;
  /** The engine to look for. Without it, it is the first one that the panel can use. */
  engine?: "docker" | "podman";
  /** The one that the server has to have. Without it, any is good. */
  fingerprint?: string;
  /** The one of the user of SSH. */
  password?: string;
  port: number;
  /** The server of the panel that this is about. For the same address, port and user, its password is the one of an empty one. */
  server?: number;
  /** The user of SSH. For Docker, it is root or one of the group docker. For Podman, the containers are the ones of this user. */
  username: string;
}

export interface ServerUpdate {
  /** Enters it in this way from now on. With "key", the panel forgets the password. */
  access?: "key" | "password";
  address?: string;
  /** The engine that the panel uses there from now on. What the panel deployed in the other one stays there. */
  engine?: "docker" | "podman";
  /** Accepts that the server has this fingerprint now, as after installing it again. */
  fingerprint?: string;
  /** Moves it also while something changes on the server. What does not end in a few seconds is left in the middle. */
  force?: boolean;
  /** Only the server of the panel can have an empty one. */
  name?: string;
  /** Another password. Another address, port or user needs it again. */
  password?: string;
  port?: number;
  tags?: string[];
  username?: string;
}

export interface ServersKey {
  createdAt: string;
  /** The line for ~/.ssh/authorized_keys of the user of each server. */
  publicKey: string;
}

export interface Session {
  /** The language that the user chose. Empty means the one of the browser. */
  locale: "" | "en" | "es";
  /** What the user can do in the panel, or on some server: servers.list says what it can do on each one. The interface uses it to hide what the user cannot use, and the server checks every request anyway. */
  permissions: string[];
  theme: "light" | "dark" | "system";
  user: User;
}

export interface SetupRequest {
  displayName?: string;
  email: string;
  /** 12 to 128 characters. */
  password: string;
}

export interface StackAbout {
  /** What to do once it is installed. Empty for a user without the permission secrets.read. */
  after: TemplateText;
  /** What a browser can open. */
  pages: StackWebPage[];
  title: string;
  /** It can be empty. */
  website: string;
}

export interface StackAcceptance {
  /** Accepts that the stack has access to the server because of a file that whoever asks did not send: the one of a repository, or the one of another release. Otherwise the answer has the code stack.needs_approval, unless it is the file that works now. For the file of a repository, the request also has to say its commit. */
  acceptAccess?: boolean;
}

export interface StackAccess {
  /** As "services.web" or "volumes.data". */
  field: string;
  /** The same ones that a container has in hostAccess. */
  reasons: string[];
}

export interface StackCheck {
  /** What gives the stack access to the server. Whoever does not have the permission host.access gets an error in place of this. */
  access: StackAccess[];
  /** The one that would be deployed. Null for a stack without a repository. */
  commit: Commit | null;
  /** The services of a profile that is not in COMPOSE_PROFILES. They are not deployed. */
  disabled: string[];
  /** The images that the server does not have. The deployment downloads them. */
  missing: string[];
  /** The ports of the server that the file publishes and that a container of outside of the stack uses now. The deployment fails while it uses them. */
  ports: StackPort[];
  /** The services that the stack has now, and that the deployment would delete. */
  removed: string[];
  services: StackCheckService[];
  /** The variables that the file uses and that have no value. They are empty. */
  unset: string[];
}

export interface StackCheckService {
  /** Whether the panel builds its image from the repository. */
  built: boolean;
  /** Empty for one that the panel builds. */
  image: string;
  name: string;
  /** The TCP ports of its containers that the file names, in ports or in expose. A domain can go to one of them. */
  ports: number[];
  /** How many containers it has. */
  replicas: number;
}

export interface StackDeploy {
  /** Accepts that the stack has access to the server because of a file that whoever asks did not send: the one of a repository, or the one of another release. Otherwise the answer has the code stack.needs_approval, unless it is the file that works now. For the file of a repository, the request also has to say its commit. */
  acceptAccess?: boolean;
  /** The whole hash of a commit. Without it, the last one of the branch. */
  commit?: string;
  /** Downloads the images again, and builds again the ones of the repository. */
  pull?: boolean;
}

export interface StackDeployment {
  /** Null while it runs. */
  finishedAt: string | null;
  /** Why it failed. Null when it did not. */
  problem: StackProblem | null;
  /** The number of its release. Zero for a stack without a repository, and when the panel started again since then. */
  release: number;
  /** Empty when the panel started again since then. */
  services: StackStep[];
  startedAt: string;
  state: "deploying" | "deployed" | "failed" | "interrupted";
}

export interface StackDetail {
  /** What its file says about the application. Null when it says nothing, as for a stack that does not come from the catalog. */
  about: StackAbout | null;
  containers: number;
  /** The last deployment that worked. Null when none did. */
  deployedAt: string | null;
  /** The last deployment. Null for a project that the panel does not have. */
  deployment: StackDeployment | null;
  /** Whether the panel has its file. The others are projects that Docker Compose created outside of the panel: they can be started and stopped, and edited after importing their file. */
  managed: boolean;
  /** Its containers. */
  members: ContainerSummary[];
  name: string;
  /** The networks that it created. */
  networks: string[];
  /** The release that works now. Null for a stack without a repository, and when none worked. */
  release: StackRelease | null;
  /** Where its code is. Null for a stack without a repository. */
  repository: StackRepository | null;
  /** How many of them run. A service that does its work and ends does not count. */
  running: number;
  /** Whether the panel itself is in it. The panel does not change that one. */
  self: boolean;
  /** The last deployment: "deploying", "deployed", "failed" or "interrupted", when the panel stopped before it ended. Empty for a project that the panel does not have. */
  state: string;
  /** How many of the ones that run say that they do not work. */
  unhealthy: number;
  /** When somebody changed it. Null for a project that the panel does not have. */
  updatedAt: string | null;
  /** The volumes that it created. They stay when the stack is deleted, unless the request says otherwise. */
  volumes: string[];
}

export interface StackLog {
  /** What comes after the events of before. */
  text: string;
}

export interface StackPort {
  /** The name of the container that uses it. */
  container: string;
  port: number;
  protocol: string;
  service: string;
}

export interface StackProblem {
  /** A code as the ones of the errors, as "stack.start_failed". */
  code: string;
  /** An explanation in English, or what the container wrote. Empty for a user without the permission secrets.read. */
  detail: string;
  /** What it is about, as "services.web". It can be empty. */
  field: string;
  /** Whether the previous container of the service is back. */
  restored: boolean;
}

export interface StackQuestion {
  /** The whole hash of the commit to check. Without it, the one that the same text would deploy. */
  commit?: string;
  /** A Compose file. The panel says which fields it does not support. Only a stack whose file is in its repository can leave it out. */
  file?: string;
  /** Asks about the last commit of the branch with the file and the variables that the stack has, as stacks.deploy. The ones of the request do not count. */
  latest?: boolean;
  name: string;
  /** Where the code is, for the services with build. Without it, a stack that has a repository keeps it. */
  repository?: StackRepositoryChoice;
  /** As in a .env file. They take the place of ${NAME} in the file. */
  variables?: string;
}

export interface StackRelease {
  branch: string;
  /** Its hash is empty when the panel could not read the repository. */
  commit: Commit;
  /** Null while it runs. */
  finishedAt: string | null;
  /** The number of the release that it goes back to, or zero. */
  goesBack: number;
  /** The images that the panel built for it. The old ones are deleted, and going back to this release builds them again. */
  images: string[];
  number: number;
  /** What started it: a person, a push to the branch, or a person who goes back to another release. */
  origin: "person" | "push" | "rollback";
  /** Why it failed. Null when it did not. */
  problem: StackProblem | null;
  startedAt: string;
  state: "deploying" | "deployed" | "failed" | "interrupted";
  /** The email of who started it. Empty for a push. */
  user: string;
}

export interface StackRepository {
  /** The account of Git that enters it. Zero for a public repository, and when somebody deleted the account. */
  account: number;
  /** The one of its server. */
  address: string;
  /** Whether a push to the branch deploys it. */
  automatic: boolean;
  branch: string;
  /** Who builds it: "railpack", "heroku", or an image of Buildpacks. Empty for its Dockerfile, or for "heroku" when it has none. */
  builder: string;
  /** The Compose file, from that folder, that each deployment reads again. Empty when the panel has the file. */
  file: string;
  /** Where the application is. Empty for the main folder. */
  folder: string;
  /** The program of its server, or "upload" for code that somebody uploaded. That one has no account, address, path or branch, and the commit of its releases is the hash of the code. */
  kind: "github" | "gitlab" | "gitea" | "upload";
  path: string;
}

export interface StackRepositoryChoice {
  /** An account of Git. Zero, or nothing, is a public repository. */
  account?: number;
  branch?: string;
  /** Who builds it: "railpack" for Railpack, "heroku" for the Buildpacks of Heroku, or another image of Buildpacks. Without it, its Dockerfile, or "heroku" when it has none. With "railpack" or "heroku", the Dockerfile only counts when a Compose file of the repository, or a name in the file, asks for it. */
  builder?: string;
  /** The hash of code that somebody uploaded, in the place of the account, the path and the branch. See code.upload and code.write. */
  code?: string;
  /** A Compose file of the repository, from that folder. Each deployment reads it again. Without it, the panel has the file. */
  file?: string;
  /** Where the application is, when it is not in the main folder. */
  folder?: string;
  /** What the code changes, for who sees the releases. Only with code: a commit has its own. */
  message?: string;
  /** The path of one of the account, or the address of a public one, as https://github.com/Open-Layer/OpenDeploy. A repository needs it, and its branch. */
  path?: string;
}

export interface StackSource {
  /** The one that works now. Null when none did. */
  deployed: StackText | null;
  /** What somebody wrote last. It is not the deployed one when its deployment failed. */
  last: StackText;
  /** The one that was deployed before that one, to go back to it. Null when there is none. */
  previous: StackText | null;
}

export interface StackStep {
  /** The bytes of its image that are here, while it is downloaded. */
  current: number;
  service: string;
  step: "waiting" | "pulling" | "building" | "creating" | "replacing" | "starting" | "checking" | "removing" | "unchanged" | "created" | "replaced" | "removed" | "failed";
  /** The bytes of its image. It grows until Docker knows all of them. */
  total: number;
}

export interface StackSummary {
  containers: number;
  /** The last deployment that worked. Null when none did. */
  deployedAt: string | null;
  /** Whether the panel has its file. The others are projects that Docker Compose created outside of the panel: they can be started and stopped, and edited after importing their file. */
  managed: boolean;
  name: string;
  /** Where its code is. Null for a stack without a repository. */
  repository: StackRepository | null;
  /** How many of them run. A service that does its work and ends does not count. */
  running: number;
  /** Whether the panel itself is in it. The panel does not change that one. */
  self: boolean;
  /** The last deployment: "deploying", "deployed", "failed" or "interrupted", when the panel stopped before it ended. Empty for a project that the panel does not have. */
  state: string;
  /** How many of the ones that run say that they do not work. */
  unhealthy: number;
  /** When somebody changed it. Null for a project that the panel does not have. */
  updatedAt: string | null;
}

export interface StackText {
  /** When it was written or deployed. */
  at: string;
  /** The Compose file. */
  file: string;
  /** The variables of the file, as in a .env file. */
  variables: string;
}

export interface StackUpdate {
  /** Accepts that the stack has access to the server because of a file that whoever asks did not send: the one of a repository, or the one of another release. Otherwise the answer has the code stack.needs_approval, unless it is the file that works now. For the file of a repository, the request also has to say its commit. */
  acceptAccess?: boolean;
  /** The whole hash of the commit to deploy. Without it, the one that works now, or the last one of another repository or branch. */
  commit?: string;
  /** Only a stack whose file is in its repository can leave it out. */
  file?: string;
  /** Downloads the images again, also the ones that the server has, to use newer ones with the same name. */
  pull?: boolean;
  /** Makes new containers also for the services that did not change. */
  recreate?: boolean;
  /** Another repository, branch or folder. The last commit of the branch is deployed then. Without it, another text is deployed with the commit that works now. */
  repository?: StackRepositoryChoice;
  /** All of them: the ones that are left out are gone. */
  variables?: string;
}

export interface StackWebPage {
  /** The port of the server. */
  port: number;
  scheme: "http" | "https";
}

export interface StackWebhook {
  address: string;
  /** Whether the panel created it in the server of the repository. Otherwise somebody has to do it there, with the address and the secret. */
  created: boolean;
  enabled: boolean;
  /** The address of the panel that an administrator chose for the webhooks. Empty when nobody did. */
  panel: string;
  /** Why the panel could not create it, as a code of the errors. Only the answer to turning it on has it. */
  problem: string;
  secret: string;
}

export interface StackWebhookChange {
  /** The address of the panel for the server of the repository. Without it, the one that an administrator chose the last time. Another one needs the permission settings.manage. */
  address?: string;
  /** Asks that server to accept any certificate of the panel, as the one that the panel makes for itself. A notice has a signature, and no secret except in GitLab. */
  anyCertificate?: boolean;
  /** Turning on one that is on gives it another address and another secret. */
  enabled: boolean;
}

export interface Status {
  /** True when nobody created the first administrator in the first hour. Starting the panel again opens it for another hour. */
  setupClosed: boolean;
  /** True while the panel has no users. Whoever opens it then creates the first administrator. */
  setupRequired: boolean;
}

export interface Subnet {
  /** Without it, Docker chooses the first address. */
  gateway?: string;
  /** The part of the range that Docker gives by itself. Without it, all of it. */
  ipRange?: string;
  range: string;
}

export interface TelegramChat {
  id: string;
  /** private, group, supergroup or channel. */
  kind: string;
  title: string;
}

export interface TelegramChats {
  /** The name of the bot. */
  bot: string;
  chats: TelegramChat[];
}

export interface TelegramSearch {
  /** The way to notify whose token to use, when there is no secret. */
  id?: number;
  /** The token of the bot. */
  secret?: string;
}

export interface TemplateDetail {
  /** What to do once it is installed. Its texts can be empty. */
  after: TemplateText;
  category: "database" | "web" | "data" | "tools" | "other";
  /** Whether somebody wrote it in this panel. The others come with the panel, and cannot change. */
  custom: boolean;
  /** Its texts can be empty. */
  description: TemplateText;
  /** A Compose file. */
  file: string;
  /** A name for the templates of the project, as "wordpress", and a number for the custom ones. */
  id: string;
  name: string;
  /** The variables of the file, in the order that the template says. */
  questions: TemplateQuestion[];
  /** When somebody changed it. Null for a template of the project. */
  updatedAt: string | null;
  /** The one of the application. It can be empty. */
  website: string;
}

export interface TemplateDraft {
  /** A Compose file. Its field x-opendeploy describes the application and its questions, and can be left out. */
  file: string;
  /** Without it, the template has the title that its file says. */
  name?: string;
}

export interface TemplateQuestion {
  /** The answers of a question of the type "choice". */
  choices: string[];
  /** What the file uses without an answer. It can be empty. */
  default: string;
  /** The length of the password that the client has to make. Zero when the person writes it. */
  generate: number;
  /** Its texts can be empty. */
  help: TemplateText;
  /** Its texts are empty when the template does not have them. */
  label: TemplateText;
  /** The name of the variable. */
  name: string;
  /** "http" or "https" when a browser can open the port. Empty when it cannot. */
  opens: string;
  /** Whether the file cannot be deployed without an answer. */
  required: boolean;
  type: "text" | "number" | "port" | "password" | "boolean" | "address" | "choice";
}

export interface TemplateSummary {
  category: "database" | "web" | "data" | "tools" | "other";
  /** Whether somebody wrote it in this panel. The others come with the panel, and cannot change. */
  custom: boolean;
  /** Its texts can be empty. */
  description: TemplateText;
  /** A name for the templates of the project, as "wordpress", and a number for the custom ones. */
  id: string;
  name: string;
  /** When somebody changed it. Null for a template of the project. */
  updatedAt: string | null;
  /** The one of the application. It can be empty. */
  website: string;
}

export interface TemplateText {
  en: string;
  /** The same as the other one when the template has only one. */
  es: string;
}

export interface Token {
  createdAt: string;
  expired: boolean;
  /** Null when it does not end. */
  expiresAt: string | null;
  id: number;
  /** The address that used it last. */
  lastRemote: string;
  /** Null when nobody used it. It can be one minute late. */
  lastUsedAt: string | null;
  name: string;
  /** Whether it can also restart a whole server, while its user is an administrator. */
  restart: boolean;
  /** The most that it can do. It never does more than its user. */
  scope: "sandboxes" | "viewer" | "operator" | "all";
  /** The only server that it reaches, or zero for every one of its user. */
  server: number;
  /** The first letters of the token, to tell it apart. */
  start: string;
}

export interface UploadedCode {
  /** The ones that can build it without a Dockerfile, by the names of its files, with the best one first: railpack and heroku. They are for the builder of the repository of a stack. Empty when the panel recognizes nothing. */
  builders: string[];
  /** The name of the Compose file of that folder. Empty when it has none. */
  compose: string;
  dockerfile: boolean;
  /** How many files it has. */
  files: number;
  /** The ones that are inside of the folder of the question, or of the main one. As many as the paths. */
  folders: string[];
  /** What identifies it, as repository.code of a stack. The same files have the same one. */
  hash: string;
  /** What the application is written in, by its files. Empty when the panel does not recognize it. */
  language: "" | "go" | "python" | "ruby" | "php" | "java" | "scala" | "node" | "dotnet";
  /** The paths of the files, in order. Only the first 1000, or fewer when they are very long. */
  paths: string[];
  /** The ones that its Dockerfile exposes. */
  ports: number[];
  /** How many bytes they add up to. */
  size: number;
}

export interface UsageHistory {
  /** The bytes of the disk where Docker keeps its data, or zero for a container. */
  diskTotal: number;
  from: string;
  /** The bytes of the server, or zero for a container. */
  memoryTotal: number;
  /** From the oldest. The panel did not measure what is missing. */
  points: UsageHistoryPoint[];
  /** The seconds of each point. */
  step: number;
  to: string;
}

export interface UsageHistoryPoint {
  at: string;
  /** The average, as a percentage: of all the processors for a server, and of one of them for a container. */
  cpu: number | null;
  cpuMax: number | null;
  /** The bytes in use. A container has none. */
  disk: number | null;
  /** The average, in bytes. */
  memory: number | null;
  memoryMax: number | null;
}

export interface User {
  /** Whether it can do everything, on every server. */
  admin: boolean;
  createdAt: string;
  /** A disabled user cannot log in. */
  disabled: boolean;
  /** The name that the interface shows. It can be empty. */
  displayName: string;
  /** The address to log in with. It is unique, in lower case. A user of before v1.0.0 has a name here until somebody writes its address. */
  email: string;
  id: number;
  /** Null when the user never logged in. */
  lastLoginAt: string | null;
  /** The role on each server of who is not an administrator. A server that is not here does not exist for the user. */
  roles: ServerRole[];
  /** Whether its login needs a code too. */
  secondFactor: boolean;
  /** How many tokens of the API it has. */
  tokens: number;
}

export interface UserUpdate {
  admin?: boolean;
  disabled?: boolean;
  displayName?: string;
  /** The address that it logs in with from now on. */
  email?: string;
  /** The role on every server: the ones that are not here are lost. An administrator has none. */
  roles?: ServerRole[];
}

export interface Version {
  /** It is dev for a build that is not a release. */
  version: string;
}

export interface Volume {
  /** Whether nobody gave it a name. Then its name is a long number. */
  anonymous: boolean;
  /** Null when its driver does not say. */
  createdAt: string | null;
  driver: string;
  /** Whether it is of the panel or of its proxy. No backup of volumes can have it. */
  internal: boolean;
  /** Their values are empty for a user without the permission secrets.read. */
  labels: Record<string, string>;
  /** Where it is in the server. */
  mountpoint: string;
  name: string;
  /** Whether it is a path or a device of the server, or could be one. A container that uses it needs the permission host.access. */
  onHost: boolean;
  /** The options of its driver. For a user without the permission secrets.read, only type, device and size have their values. */
  options: Record<string, string>;
  /** Whether it holds the data of the panel. */
  panel: boolean;
  scope: string;
  /** The name of the stack that has the volume, or nothing. */
  stack: string;
  /** The names of the containers that use it. */
  usedBy: string[];
}

export interface VolumeEntry {
  changedAt: string;
  group: number;
  kind: "folder" | "file" | "link" | "other";
  /** Its permissions, in octal. */
  mode: string;
  name: string;
  /** In bytes. Only for a file. */
  size: number;
  /** Where a link goes. The panel does not follow it. */
  target: string;
  /** The number of its owner. */
  user: number;
}

export interface VolumeFile {
  /** Whether it is not text. Then text is empty. */
  binary: boolean;
  changedAt: string;
  /** Whether the file has more than the answer. */
  cut: boolean;
  path: string;
  /** In bytes. */
  size: number;
  /** At most its first 512 KiB. */
  text: string;
}

export interface VolumeFolder {
  /** First the folders, and each group by its names. */
  entries: VolumeEntry[];
  /** Whether the folder has more than what an answer can have. */
  more: boolean;
  path: string;
}

export interface VolumeSizes {
  /** In bytes, by the name of the volume. The volumes of some drivers have no size. */
  sizes: Record<string, number>;
}

/** The parameters, the body and the result of each operation. */
export interface Operations {
  /** Changes the email of the user of the session. */
  accountChangeEmail: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: EmailChange;
    result: User;
  };
  /** Changes the password of the user of the session. */
  accountChangePassword: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: PasswordChange;
    result: NewSession;
  };
  /** Changes the name and the preferences of the user of the session. */
  accountUpdate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: AccountUpdate;
    result: Session;
  };
  /** Lists the problems of the servers that the user has a role on. */
  alertsList: {
    path: Record<string, never>;
    query: {
      /** Only the ones that ended and are older than this one, as next says. */
      before?: number;
      /** Only the ones of now. */
      open?: boolean;
    };
    body: undefined;
    result: AlertPage;
  };
  /** Returns when there is an alert of each kind. */
  alertsRules: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: AlertRule[];
  };
  /** Changes when there is an alert, on every server. */
  alertsSetRules: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: AlertRules;
    result: AlertRule[];
  };
  /** Stops the messages about an open alert, or lets them again. */
  alertsSilence: {
    path: {
      /** The identifier of the alert. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: AlertSilence;
    result: void;
  };
  /** Returns what people did in the panel, and what the panel refused. */
  auditList: {
    path: Record<string, never>;
    query: {
      /** Only the actions of a kind: what they have before the dot. */
      area?: string;
      /** Only what is older than this entry, as next says. */
      before?: number;
      /** Only what happened from this moment on. */
      from?: string;
      /** How many entries to return at most. Zero, or nothing, is 200. */
      limit?: number;
      /** Only what the panel refused, and what failed. */
      problems?: boolean;
      /** Only what was about this server. */
      server?: number;
      /** Only what happened before this moment. */
      to?: string;
      /** Only what this user did. */
      user?: string;
    };
    body: undefined;
    result: AuditPage;
  };
  /** Returns the names of who is in the audit log. */
  auditPeople: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: AuditPeople;
  };
  /** Starts a session with an email and a password. */
  authLogin: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: LoginRequest;
    result: NewSession;
  };
  /** Ends the session. */
  authLogout: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Returns the user of the session and what it can do. */
  authSession: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Session;
  };
  /** Tries a place, and stores nothing. */
  backupPlacesCheck: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: BackupPlaceCheck;
    result: BackupPlaceFound;
  };
  /** Adds a place for the backups, after trying it. */
  backupPlacesCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: BackupPlaceFields;
    result: BackupPlace;
  };
  /** Creates the key of a place of SSH that does not exist yet. */
  backupPlacesCreateKey: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: BackupPlaceKey;
  };
  /** Forgets a place that no backup uses. The copies that it has stay there. */
  backupPlacesDelete: {
    path: {
      /** The identifier of the place. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the places where the backups of every server go. */
  backupPlacesList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: BackupPlace[];
  };
  /** Changes a place, after trying it. */
  backupPlacesUpdate: {
    path: {
      /** The identifier of the place. */
      id: number;
    };
    query: Record<string, never>;
    body: BackupPlaceFields;
    result: BackupPlace;
  };
  /** Stops a copy or a restoration that runs, or that waits. */
  backupRunsCancel: {
    path: {
      /** The identifier of the copy or of the restoration. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Deletes a copy from its place and from the history. */
  backupRunsDelete: {
    path: {
      /** The identifier of the copy or of the restoration. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Describes a copy or a restoration. */
  backupRunsGet: {
    path: {
      /** The identifier of the copy or of the restoration. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: BackupRun;
  };
  /** Lists the last copies and restorations of the server, the new ones first. */
  backupRunsList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: BackupRun[];
  };
  /** Brings a copy back. */
  backupRunsRestore: {
    path: {
      /** The identifier of the copy. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: BackupRestore;
    result: BackupRun;
  };
  /** Says that a server that is not the one of the last copies has its data, so the copies run again. */
  backupsConfirmServer: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Adds a backup. */
  backupsCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: BackupFields;
    result: Backup;
  };
  /** Deletes a backup. Its copies stay in their places and in the history. */
  backupsDelete: {
    path: {
      /** The identifier of the backup. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the backups of the server, with the last copy of each one. */
  backupsList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Backup[];
  };
  /** Lists the places that a backup of the server can use. */
  backupsPlaces: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: BackupPlaceName[];
  };
  /** Runs a backup now, once for each of its places. */
  backupsRun: {
    path: {
      /** The identifier of the backup. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: BackupRun[];
  };
  /** Looks for copies in a place that the panel does not know. */
  backupsSearch: {
    path: {
      /** The identifier of the place. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: BackupsFound;
  };
  /** Says whether the copies of the server can run. */
  backupsState: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: BackupState;
  };
  /** Changes a backup. Its copies stay. */
  backupsUpdate: {
    path: {
      /** The identifier of the backup. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: BackupFields;
    result: Backup;
  };
  /** Adds a certificate with its key, for the domains of the server. */
  certificatesCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: CertificateFiles;
    result: Certificate;
  };
  /** Deletes a certificate that no domain uses. */
  certificatesDelete: {
    path: {
      /** The identifier of the certificate. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the certificates that people brought to the server. */
  certificatesList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Certificate[];
  };
  /** Puts another certificate in the place of one, as before it ends. */
  certificatesUpdate: {
    path: {
      /** The identifier of the certificate. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: CertificateFiles;
    result: Certificate;
  };
  /** Adds a health check. The panel visits it from its own server. */
  checksCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: HealthCheckFields;
    result: HealthCheck;
  };
  /** Deletes a health check and its history. */
  checksDelete: {
    path: {
      /** The identifier of the health check. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Returns how the visits of a health check went in the last day or month. */
  checksHistory: {
    path: {
      /** The identifier of the health check. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Without it, the last day. */
      last?: "day" | "month";
    };
    body: undefined;
    result: HealthHistory;
  };
  /** Lists the health checks of the server. */
  checksList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: HealthCheck[];
  };
  /** Visits what a health check says, without storing it. */
  checksTest: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: HealthCheckDraft;
    result: HealthVisit;
  };
  /** Changes a health check. */
  checksUpdate: {
    path: {
      /** The identifier of the health check. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: HealthCheckFields;
    result: HealthCheck;
  };
  /** Says what the code that somebody uploaded has, to deploy it. */
  codeGet: {
    path: {
      /** The hash of the code. The one of a stack is in the commit of its releases. */
      hash: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The folder of the application. Without it, the main one. */
      folder?: string;
    };
    body: undefined;
    result: UploadedCode;
  };
  /** Reads a file of the code that somebody uploaded, of up to 256 KiB. */
  codeRead: {
    path: {
      /** The hash of the code. */
      hash: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The path of the file, from the main folder. */
      path: string;
    };
    body: undefined;
    result: CodeContent;
  };
  /** Receives the code of an application, as a .zip or a .tar.gz file. */
  codeUpload: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: Blob;
    result: UploadedCode;
  };
  /** Writes the code of an application file by file, or changes some files of another one. */
  codeWrite: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: CodeChange;
    result: UploadedCode;
  };
  /** Creates a container and starts it. */
  containersCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The project where the container goes. It does not change the name, nor the networks. */
      project?: number;
    };
    body: ContainerConfig;
    result: ContainerChange;
  };
  /** Deletes a container. */
  containersDelete: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Deletes it also if it runs. */
      force?: boolean;
      /** Deletes also its volumes without a name. */
      volumes?: boolean;
    };
    body: undefined;
    result: void;
  };
  /** Describes a container. */
  containersGet: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ContainerDetail;
  };
  /** Returns the description of a container as Docker writes it. */
  containersInspect: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: unknown;
  };
  /** Ends a container at once, without time to finish. */
  containersKill: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the containers, also the stopped ones. */
  containersList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ContainerSummary[];
  };
  /** Follows the log of a container. */
  containersLogs: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Sends the lines after this moment. tail has no effect then. */
      since?: string;
      /** How many of the last lines to send first. Zero, or nothing, sends only the new ones. */
      tail?: number;
    };
    body: undefined;
    result: LogBatch;
  };
  /** Freezes the processes of a container. */
  containersPause: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Creates a container again with the image that has its name now. */
  containersRenew: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ContainerChange;
  };
  /** Stops a container and starts it again. */
  containersRestart: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Starts a container. */
  containersStart: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Follows the use of resources of a container. */
  containersStats: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ContainerUsage;
  };
  /** Stops a container, and gives it time to end. */
  containersStop: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Opens a terminal inside a container. */
  containersTerminal: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The width of the terminal, in characters. */
      cols?: number;
      /** What to run, one word in each parameter. Without it, bash or sh. */
      command?: string[];
      /** The height of the terminal, in characters. */
      rows?: number;
      /** The user inside the container. Without it, the one of the container. */
      user?: string;
    };
    body: undefined;
    result: void;
  };
  /** Lets the processes of a paused container go on. */
  containersUnpause: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Changes a container. */
  containersUpdate: {
    path: {
      /** The identifier or the name of the container. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Makes a new container also when nothing changed, as to use a newer image with the same name. */
      recreate?: boolean;
    };
    body: ContainerConfig;
    result: ContainerChange;
  };
  /** Follows how much processor and memory each container uses. */
  containersUsage: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ContainersUsage;
  };
  /** Gives a domain to an application. */
  domainsCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: DomainFields;
    result: Domain;
  };
  /** Deletes a domain. Its application goes on. */
  domainsDelete: {
    path: {
      /** The identifier of the domain. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the domains of the server, with the state of each certificate. */
  domainsList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Domain[];
  };
  /** Changes a domain. */
  domainsUpdate: {
    path: {
      /** The identifier of the domain. */
      id: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: DomainFields;
    result: Domain;
  };
  /** Adds an account of Git. */
  gitAccountsCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: NewGitAccount;
    result: GitAccount;
  };
  /** Deletes an account of Git and its token. */
  gitAccountsDelete: {
    path: {
      /** The identifier of the account. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the accounts of Git. */
  gitAccountsList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: GitAccount[];
  };
  /** Changes the name or the token of an account of Git. */
  gitAccountsUpdate: {
    path: {
      /** The identifier of the account. */
      id: number;
    };
    query: Record<string, never>;
    body: GitAccountUpdate;
    result: GitAccount;
  };
  /** Deletes an image, or one of its names. */
  imagesDelete: {
    path: {
      /** The identifier of the image, or one of its names. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Deletes it also if it has several names, or if stopped containers use it. */
      force?: boolean;
    };
    body: undefined;
    result: ImageRemoval;
  };
  /** Describes an image. */
  imagesGet: {
    path: {
      /** The identifier of the image, or one of its names. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ImageDetail;
  };
  /** Lists the images. */
  imagesList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ImageSummary[];
  };
  /** Downloads an image and follows its progress. */
  imagesPull: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: PullRequest;
    result: PullProgress;
  };
  /** Gives an image another name. */
  imagesTag: {
    path: {
      /** The identifier of the image, or one of its names. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: ImageTag;
    result: void;
  };
  /** Returns this contract. */
  metaContract: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: unknown;
  };
  /** Says whether the panel works. */
  metaHealth: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Health;
  };
  /** Says whether the panel still needs its first administrator. */
  metaStatus: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Status;
  };
  /** Returns the version of the panel. */
  metaVersion: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Version;
  };
  /** Puts a container in a network. */
  networksConnect: {
    path: {
      /** The identifier or the name of the network. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: NetworkConnection;
    result: void;
  };
  /** Creates a network. */
  networksCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: NewNetwork;
    result: NetworkDetail;
  };
  /** Deletes a network. */
  networksDelete: {
    path: {
      /** The identifier or the name of the network. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Takes a container out of a network. */
  networksDisconnect: {
    path: {
      /** The identifier or the name of the container. */
      container: string;
      /** The identifier or the name of the network. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Describes a network, with the containers that are in it. */
  networksGet: {
    path: {
      /** The identifier or the name of the network. */
      id: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: NetworkDetail;
  };
  /** Lists the networks. */
  networksList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: NetworkSummary[];
  };
  /** Adds a way to notify: email, Telegram or a webhook. */
  notificationsCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: NotificationChannelDraft;
    result: NotificationChannel;
  };
  /** Deletes a way to notify, and the messages that it did not send. */
  notificationsDelete: {
    path: {
      /** The identifier of the way to notify. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the ways to notify. */
  notificationsList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: NotificationChannel[];
  };
  /** Lists who wrote to a bot of Telegram in the last day. */
  notificationsTelegramChats: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: TelegramSearch;
    result: TelegramChats;
  };
  /** Sends a test with a way to notify, also when it is off. */
  notificationsTest: {
    path: {
      /** The identifier of the way to notify. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Sends a test with a way to notify, without storing it. */
  notificationsTry: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: NotificationTest;
    result: void;
  };
  /** Changes a way to notify. */
  notificationsUpdate: {
    path: {
      /** The identifier of the way to notify. */
      id: number;
    };
    query: Record<string, never>;
    body: NotificationChannelDraft;
    result: NotificationChannel;
  };
  /** Asks now for the last version of the panel. */
  panelCheck: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: PanelVersion;
  };
  /** Updates the panel. */
  panelUpdate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: PanelUpdate;
    result: void;
  };
  /** Says whether there is another version of the panel, and how its last update went. */
  panelVersion: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: PanelVersion;
  };
  /** Deletes a pod with its containers. */
  podsDelete: {
    path: {
      /** The name or the identifier of the pod. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Deletes it also if some of its containers run. */
      force?: boolean;
    };
    body: undefined;
    result: void;
  };
  /** Describes a pod. */
  podsGet: {
    path: {
      /** The name or the identifier of the pod. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Pod;
  };
  /** Lists the pods. */
  podsList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Pod[];
  };
  /** Stops the containers of a pod and starts them again. */
  podsRestart: {
    path: {
      /** The name or the identifier of the pod. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Starts the containers of a pod. */
  podsStart: {
    path: {
      /** The name or the identifier of the pod. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Stops the containers of a pod, and gives them time to end. */
  podsStop: {
    path: {
      /** The name or the identifier of the pod. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the ports of the server that the containers use. */
  portsList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Port[];
  };
  /** Puts a stack or a container in a project. */
  projectsAdd: {
    path: {
      kind: "stack" | "container";
      /** The name of the stack or of the container. */
      name: string;
      project: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Project;
  };
  /** Creates a project without anything in it, and a network for it. */
  projectsCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: ProjectFields;
    result: Project;
  };
  /** Deletes a project, and nothing of what it has. */
  projectsDelete: {
    path: {
      project: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Describes a project. */
  projectsGet: {
    path: {
      project: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Project;
  };
  /** Lists the projects of the server, with the names of what each one has. */
  projectsList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Project[];
  };
  /** Takes a stack or a container out of a project. It goes on as it is. */
  projectsRemove: {
    path: {
      kind: "stack" | "container";
      /** The name of the stack or of the container. */
      name: string;
      project: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Changes the name and the description of a project. */
  projectsUpdate: {
    path: {
      project: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: ProjectFields;
    result: Project;
  };
  /** Turns the proxy of the server off. */
  proxyDelete: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Describes the proxy of the server. */
  proxyGet: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Proxy;
  };
  /** Turns the proxy of the server on, or changes how it is. */
  proxySet: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: ProxySettings;
    result: Proxy;
  };
  /** Tries the connection with a registry. */
  registriesCheck: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: RegistryCheck;
    result: void;
  };
  /** Adds a registry. */
  registriesCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: NewRegistry;
    result: Registry;
  };
  /** Deletes a registry and its credentials. */
  registriesDelete: {
    path: {
      /** The identifier of the registry. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the registries. */
  registriesList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Registry[];
  };
  /** Changes a registry. */
  registriesUpdate: {
    path: {
      /** The identifier of the registry. */
      id: number;
    };
    query: Record<string, never>;
    body: RegistryUpdate;
    result: Registry;
  };
  /** Lists the accounts that a stack of this server can use. */
  repositoriesAccounts: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: GitAccountChoice[];
  };
  /** Lists the branches of a repository. */
  repositoriesBranches: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** An account of Git. Zero, or nothing, is a public repository. */
      account?: number;
      /** The path of one of the account, or the address of a public one. */
      repository: string;
    };
    body: undefined;
    result: string[];
  };
  /** Says what a repository has, to deploy it. */
  repositoriesInspect: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: RepositoryQuestion;
    result: RepositoryLook;
  };
  /** Lists the repositories that an account reaches. */
  repositoriesList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The identifier of the account. */
      account: number;
    };
    body: undefined;
    result: Repository[];
  };
  /** Returns the roles of the panel and what each one can do. */
  rolesList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: AccessModel;
  };
  /** Deletes a sandbox, with everything that it has. */
  sandboxesClose: {
    path: {
      /** The name of the sandbox. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Describes a sandbox. */
  sandboxesGet: {
    path: {
      /** The name of the sandbox. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Sandbox;
  };
  /** Lists the sandboxes that run on the server. */
  sandboxesList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Sandbox[];
  };
  /** Opens a sandbox: a container to try code, which ends by itself. */
  sandboxesOpen: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: NewSandbox;
    result: Sandbox;
  };
  /** Says what a sandbox of the server can have. */
  sandboxesOptions: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: SandboxOptions;
  };
  /** Reads a file of a sandbox, of up to 512 KiB. */
  sandboxesRead: {
    path: {
      /** The name of the sandbox. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** From /workspace, unless it starts with /. */
      path?: string;
    };
    body: undefined;
    result: SandboxContent;
  };
  /** Runs a command in a sandbox, and answers when it ends. */
  sandboxesRun: {
    path: {
      /** The name of the sandbox. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: SandboxCommand;
    result: SandboxOutput;
  };
  /** Writes files in a sandbox, and creates their folders. */
  sandboxesWrite: {
    path: {
      /** The name of the sandbox. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: SandboxFiles;
    result: void;
  };
  /** Turns on the second factor of the user of the session. */
  secondFactorConfirm: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: SecondFactorConfirm;
    result: RecoveryCodes;
  };
  /** Says whether the user of the session has a second factor. */
  secondFactorGet: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: SecondFactor;
  };
  /** Replaces the codes to recover the access. The ones of before stop working. */
  secondFactorRenewCodes: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: SecondFactorProof;
    result: RecoveryCodes;
  };
  /** Creates a secret for an application of codes. */
  secondFactorStart: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: SecondFactorStart;
    result: SecondFactorPairing;
  };
  /** Turns off the second factor of the user of the session. */
  secondFactorStop: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: SecondFactorProof;
    result: void;
  };
  /** Tries to enter a server, and says whether it has Docker or Podman. */
  serversCheck: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: ServerTarget;
    result: ServerCheck;
  };
  /** Tries again to connect to a server, and looks again for its engine. */
  serversConnect: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Server;
  };
  /** Adds a server. */
  serversCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: NewServer;
    result: Server;
  };
  /** Deletes a server from the panel. */
  serversDelete: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Deletes it also while something changes on it. What does not end in a few seconds is left in the middle. */
      force?: boolean;
    };
    body: undefined;
    result: void;
  };
  /** Returns the fingerprint that a server has now. */
  serversFingerprint: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ServerFingerprint;
  };
  /** Describes a server. */
  serversGet: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Server;
  };
  /** Installs Docker or Podman on another server that has none. */
  serversInstallEngine: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: EngineChoice;
    result: Server;
  };
  /** Returns the public key of the panel for the servers. */
  serversKey: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: ServersKey;
  };
  /** Lists the servers that the user has a role on. */
  serversList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Server[];
  };
  /** Returns the state of every server that the user has a role on. */
  serversOverview: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: ServerOverview[];
  };
  /** Creates another key for the servers, in the place of the one of now. */
  serversRenewKey: {
    path: Record<string, never>;
    query: {
      /** Does it also while something changes on the servers. What does not end in a few seconds is left in the middle. */
      force?: boolean;
    };
    body: undefined;
    result: ServersKey;
  };
  /** Restarts a whole server, and not only its containers. */
  serversRestart: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Restarts it also while the panel changes something on it, which is left in the middle. */
      force?: boolean;
    };
    body: undefined;
    result: void;
  };
  /** Opens a terminal on a server, outside of its containers. */
  serversTerminal: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The width of the terminal, in characters. */
      cols?: number;
      /** The height of the terminal, in characters. */
      rows?: number;
    };
    body: undefined;
    result: void;
  };
  /** Changes a server. */
  serversUpdate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: ServerUpdate;
    result: Server;
  };
  /** Returns how much the server used in the last hour, day or month. */
  serversUsage: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The name of a container, for its history in the place of the one of the server. */
      container?: string;
      /** Without it, the last day. */
      last?: "hour" | "day" | "month";
    };
    body: undefined;
    result: UsageHistory;
  };
  /** Creates the first administrator. */
  setupCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: SetupRequest;
    result: NewSession;
  };
  /** Stops the deployment that is running. */
  stacksCancel: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Says what deploying a file would do, and changes nothing. */
  stacksCheck: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: StackQuestion;
    result: StackCheck;
  };
  /** Stores a new stack and starts to deploy it. */
  stacksCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: NewStack;
    result: StackDetail;
  };
  /** Deletes a stack, with its containers and its networks. */
  stacksDelete: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Deletes also its volumes, and the data in them. Nobody can bring it back. */
      volumes?: boolean;
    };
    body: undefined;
    result: void;
  };
  /** Deploys the last commit of the repository of a stack, or another one. */
  stacksDeploy: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: StackDeploy;
    result: StackDetail;
  };
  /** Describes a stack. */
  stacksGet: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackDetail;
  };
  /** Lists the stacks, and the projects of Docker Compose that the panel does not have. */
  stacksList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackSummary[];
  };
  /** Follows what the builds of a release write. */
  stacksLog: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The number of the release. */
      number: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackLog;
  };
  /** Follows the last deployment of a stack. */
  stacksProgress: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackDeployment;
  };
  /** Lists the last deployments of a stack with a repository. */
  stacksReleases: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackRelease[];
  };
  /** Deploys again what a stack has, with the newest images. */
  stacksRenew: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackDetail;
  };
  /** Restarts the containers of a stack. */
  stacksRestart: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Goes back to a release. */
  stacksRollback: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The number of the release. */
      number: number;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: StackAcceptance | undefined;
    result: StackDetail;
  };
  /** Turns on or off that a push deploys a stack. */
  stacksSetWebhook: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: StackWebhookChange;
    result: StackWebhook;
  };
  /** Returns the file and the variables of a stack. */
  stacksSource: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackSource;
  };
  /** Starts the containers of a stack, in the order that they need each other. */
  stacksStart: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Stops the containers of a stack, in the opposite order. */
  stacksStop: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Stores another text for a stack and starts to deploy it. */
  stacksUpdate: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: StackUpdate;
    result: StackDetail;
  };
  /** Returns the webhook that deploys a stack after a push. */
  stacksWebhook: {
    path: {
      /** The name of the stack. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: StackWebhook;
  };
  /** Returns the space that the resources of Docker use. */
  systemDiskUsage: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: DiskUsage;
  };
  /** Follows what happens in Docker. */
  systemEvents: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** Sends first the events after this moment that Docker still remembers. Without it, the stream only has the new events. */
      since?: string;
    };
    body: undefined;
    result: EngineEvent;
  };
  /** Describes Docker Engine and the server that it runs on. */
  systemInfo: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: EngineInfo;
  };
  /** Follows the processor, the memory and the storage of the server. */
  systemMetrics: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: HostSample;
  };
  /** Returns the state of the server and the counts of Docker. */
  systemOverview: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Overview;
  };
  /** Deletes unused resources. */
  systemPrune: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: PruneRequest;
    result: PruneReport;
  };
  /** Adds a custom template. */
  templatesCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: TemplateDraft;
    result: TemplateDetail;
  };
  /** Deletes a custom template. */
  templatesDelete: {
    path: {
      /** The identifier of the template. */
      id: string;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Returns a template with its file and its questions. */
  templatesGet: {
    path: {
      /** The identifier of the template. */
      id: string;
    };
    query: Record<string, never>;
    body: undefined;
    result: TemplateDetail;
  };
  /** Lists the templates of the project and the custom ones. */
  templatesList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: TemplateSummary[];
  };
  /** Changes a custom template. */
  templatesUpdate: {
    path: {
      /** The identifier of the template. */
      id: string;
    };
    query: Record<string, never>;
    body: TemplateDraft;
    result: TemplateDetail;
  };
  /** Creates a token for a program. */
  tokensCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: NewAccessToken;
    result: CreatedToken;
  };
  /** Deletes a token of the user of the session. The programs that use it stop working. */
  tokensDelete: {
    path: {
      /** The identifier of the token. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Lists the tokens of the user of the session. */
  tokensList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Token[];
  };
  /** Asks the registries now which images are old. */
  updatesCheck: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** The identifier or the name of a container. */
      container?: string;
      /** The name of a stack. */
      stack?: string;
    };
    body: undefined;
    result: ImageUpdate[];
  };
  /** Says which images of a server are old. */
  updatesList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: ImageUpdate[];
  };
  /** Creates a user. */
  usersCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: NewUser;
    result: User;
  };
  /** Deletes a user and its sessions. */
  usersDelete: {
    path: {
      /** The identifier of the user. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Deletes a token of a user. */
  usersDeleteToken: {
    path: {
      /** The identifier of the user. */
      id: number;
      /** The identifier of the token. */
      token: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Returns a user. */
  usersGet: {
    path: {
      /** The identifier of the user. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: User;
  };
  /** Lists the users. */
  usersList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: User[];
  };
  /** Turns off the second factor of another user, who lost the phone and the codes. */
  usersResetSecondFactor: {
    path: {
      /** The identifier of the user. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Gives a user a new password. */
  usersSetPassword: {
    path: {
      /** The identifier of the user. */
      id: number;
    };
    query: Record<string, never>;
    body: NewPassword;
    result: void;
  };
  /** Lists the tokens of a user. */
  usersTokens: {
    path: {
      /** The identifier of the user. */
      id: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Token[];
  };
  /** Changes the name, the roles or the state of a user. */
  usersUpdate: {
    path: {
      /** The identifier of the user. */
      id: number;
    };
    query: Record<string, never>;
    body: UserUpdate;
    result: User;
  };
  /** Creates a volume. */
  volumesCreate: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: NewVolume;
    result: Volume;
  };
  /** Deletes a volume and its data. */
  volumesDelete: {
    path: {
      /** The name of the volume. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
  /** Downloads a file of a volume. */
  volumesDownload: {
    path: {
      /** The name of the volume. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** From the main folder of the volume, which is /. */
      path?: string;
    };
    body: undefined;
    result: void;
  };
  /** Reads a file of a volume, when it is text. */
  volumesFile: {
    path: {
      /** The name of the volume. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** From the main folder of the volume, which is /. */
      path?: string;
    };
    body: undefined;
    result: VolumeFile;
  };
  /** Lists what a folder of a volume has. */
  volumesFiles: {
    path: {
      /** The name of the volume. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: {
      /** From the main folder of the volume, which is /. */
      path?: string;
    };
    body: undefined;
    result: VolumeFolder;
  };
  /** Describes a volume. */
  volumesGet: {
    path: {
      /** The name of the volume. */
      name: string;
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Volume;
  };
  /** Lists the volumes. */
  volumesList: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: Volume[];
  };
  /** Measures the volumes. */
  volumesSizes: {
    path: {
      /** The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`. */
      server: number;
    };
    query: Record<string, never>;
    body: undefined;
    result: VolumeSizes;
  };
  /** Receives from a server of repositories that somebody pushed to a branch. */
  webhooksReceive: {
    path: {
      /** The random part of the address of the webhook. */
      key: string;
    };
    query: Record<string, never>;
    body: undefined;
    result: void;
  };
}

/** The permission that an operation can need. */
export type OperationPermission = "audit.read" | "authenticated" | "backups.manage" | "checks.manage" | "containers.exec" | "containers.run" | "destinations.manage" | "domains.manage" | "git.manage" | "host.access" | "notifications.manage" | "public" | "registries.manage" | "resources.read" | "resources.write" | "sandboxes.use" | "secrets.read" | "servers.manage" | "servers.restart" | "settings.manage" | "system.prune" | "templates.manage" | "users.manage";

/** The values of alertKinds that the API uses, in its order. */
export const alertKinds = ["server_cpu", "server_memory", "server_disk", "server_offline", "container_stopped", "container_unhealthy", "check_failed", "certificate_ending", "backup_failed", "deploy_failed", "image_outdated"] as const;
export type AlertKind = (typeof alertKinds)[number];

/** The values of auditActions that the API uses, in its order. */
export const auditActions = ["access.read", "access.recover", "account.changeEmail", "account.changePassword", "account.update", "alerts.setRules", "alerts.silence", "auth.login", "auth.logout", "backupPlaces.create", "backupPlaces.delete", "backupPlaces.update", "backupRuns.cancel", "backupRuns.delete", "backupRuns.restore", "backups.confirmServer", "backups.create", "backups.delete", "backups.run", "backups.search", "backups.update", "certificates.create", "certificates.delete", "certificates.update", "checks.create", "checks.delete", "checks.update", "code.upload", "code.write", "containers.create", "containers.delete", "containers.kill", "containers.pause", "containers.renew", "containers.restart", "containers.start", "containers.stop", "containers.terminal", "containers.unpause", "containers.update", "domains.create", "domains.delete", "domains.update", "gitAccounts.create", "gitAccounts.delete", "gitAccounts.update", "images.delete", "images.pull", "images.tag", "networks.connect", "networks.create", "networks.delete", "networks.disconnect", "notifications.create", "notifications.delete", "notifications.update", "panel.update", "pods.delete", "pods.restart", "pods.start", "pods.stop", "projects.add", "projects.create", "projects.delete", "projects.remove", "projects.update", "proxy.delete", "proxy.set", "registries.create", "registries.delete", "registries.update", "sandboxes.close", "sandboxes.open", "sandboxes.run", "sandboxes.write", "secondFactor.confirm", "secondFactor.renewCodes", "secondFactor.start", "secondFactor.stop", "servers.connect", "servers.create", "servers.delete", "servers.installEngine", "servers.renewKey", "servers.restart", "servers.terminal", "servers.update", "setup.create", "stacks.cancel", "stacks.create", "stacks.delete", "stacks.deploy", "stacks.renew", "stacks.restart", "stacks.rollback", "stacks.setWebhook", "stacks.start", "stacks.stop", "stacks.update", "system.prune", "templates.create", "templates.delete", "templates.update", "tokens.create", "tokens.delete", "updates.check", "users.create", "users.delete", "users.deleteToken", "users.resetSecondFactor", "users.setPassword", "users.update", "volumes.create", "volumes.delete", "volumes.download", "volumes.file", "webhooks.receive"] as const;
export type AuditAction = (typeof auditActions)[number];

/** The values of auditAreas that the API uses, in its order. */
export const auditAreas = ["access", "account", "alerts", "auth", "backupPlaces", "backupRuns", "backups", "certificates", "checks", "code", "containers", "domains", "gitAccounts", "images", "networks", "notifications", "panel", "pods", "projects", "proxy", "registries", "sandboxes", "secondFactor", "servers", "setup", "stacks", "system", "templates", "tokens", "updates", "users", "volumes", "webhooks"] as const;
export type AuditArea = (typeof auditAreas)[number];

/** The values of auditFacts that the API uses, in its order. */
export const auditFacts = ["operation", "id", "name", "user", "email", "admin", "disabled", "roles", "recovery_code", "token", "scope", "restart", "days", "address", "engine", "fingerprint", "force", "registry", "credentials", "account", "template", "stack", "release", "import", "commit", "code", "enabled", "container", "container_user", "pod", "image", "recreated", "volume", "file", "network", "containers", "images", "volumes", "networks", "build_cache", "domain", "domains", "kind", "names", "http", "https", "authority", "backup", "copy", "place", "found", "version", "access", "check", "channel", "silent", "project", "sandbox", "internet", "public"] as const;
export type AuditFact = (typeof auditFacts)[number];

/** The values of permissions that the API uses, in its order. */
export const permissions = ["resources.read", "secrets.read", "resources.write", "containers.run", "containers.exec", "sandboxes.use", "host.access", "domains.manage", "backups.manage", "checks.manage", "system.prune", "servers.manage", "servers.restart", "registries.manage", "git.manage", "destinations.manage", "notifications.manage", "templates.manage", "users.manage", "audit.read", "settings.manage"] as const;
export type Permission = (typeof permissions)[number];

/** The values of roles that the API uses, in its order. */
export const roles = ["admin", "operator", "viewer"] as const;
export type Role = (typeof roles)[number];

/** How to call each operation. */
export const operations = {
  accountChangeEmail: { id: "account.changeEmail", method: "PUT", path: "/account/email", permission: "authenticated", kind: "json" },
  accountChangePassword: { id: "account.changePassword", method: "POST", path: "/account/password", permission: "authenticated", kind: "json" },
  accountUpdate: { id: "account.update", method: "PATCH", path: "/account", permission: "authenticated", kind: "json" },
  alertsList: { id: "alerts.list", method: "GET", path: "/alerts", permission: "authenticated", kind: "json" },
  alertsRules: { id: "alerts.rules", method: "GET", path: "/alerts/rules", permission: "notifications.manage", kind: "json" },
  alertsSetRules: { id: "alerts.setRules", method: "PUT", path: "/alerts/rules", permission: "notifications.manage", kind: "json" },
  alertsSilence: { id: "alerts.silence", method: "POST", path: "/servers/{server}/alerts/{id}/silence", permission: "resources.write", kind: "json" },
  auditList: { id: "audit.list", method: "GET", path: "/audit", permission: "audit.read", kind: "json" },
  auditPeople: { id: "audit.people", method: "GET", path: "/audit/people", permission: "audit.read", kind: "json" },
  authLogin: { id: "auth.login", method: "POST", path: "/auth/login", permission: "public", kind: "json" },
  authLogout: { id: "auth.logout", method: "POST", path: "/auth/logout", permission: "authenticated", kind: "json" },
  authSession: { id: "auth.session", method: "GET", path: "/auth/session", permission: "authenticated", kind: "json" },
  backupPlacesCheck: { id: "backupPlaces.check", method: "POST", path: "/backup-places/check", permission: "destinations.manage", kind: "json" },
  backupPlacesCreate: { id: "backupPlaces.create", method: "POST", path: "/backup-places", permission: "destinations.manage", kind: "json" },
  backupPlacesCreateKey: { id: "backupPlaces.createKey", method: "POST", path: "/backup-places/keys", permission: "destinations.manage", kind: "json" },
  backupPlacesDelete: { id: "backupPlaces.delete", method: "DELETE", path: "/backup-places/{id}", permission: "destinations.manage", kind: "json" },
  backupPlacesList: { id: "backupPlaces.list", method: "GET", path: "/backup-places", permission: "destinations.manage", kind: "json" },
  backupPlacesUpdate: { id: "backupPlaces.update", method: "PUT", path: "/backup-places/{id}", permission: "destinations.manage", kind: "json" },
  backupRunsCancel: { id: "backupRuns.cancel", method: "POST", path: "/servers/{server}/backup-runs/{id}/cancel", permission: "backups.manage", kind: "json" },
  backupRunsDelete: { id: "backupRuns.delete", method: "DELETE", path: "/servers/{server}/backup-runs/{id}", permission: "backups.manage", kind: "json" },
  backupRunsGet: { id: "backupRuns.get", method: "GET", path: "/servers/{server}/backup-runs/{id}", permission: "resources.read", kind: "json" },
  backupRunsList: { id: "backupRuns.list", method: "GET", path: "/servers/{server}/backup-runs", permission: "resources.read", kind: "json" },
  backupRunsRestore: { id: "backupRuns.restore", method: "POST", path: "/servers/{server}/backup-runs/{id}/restore", permission: "backups.manage", kind: "json" },
  backupsConfirmServer: { id: "backups.confirmServer", method: "POST", path: "/servers/{server}/backup-state/confirm", permission: "host.access", kind: "json" },
  backupsCreate: { id: "backups.create", method: "POST", path: "/servers/{server}/backups", permission: "backups.manage", kind: "json" },
  backupsDelete: { id: "backups.delete", method: "DELETE", path: "/servers/{server}/backups/{id}", permission: "backups.manage", kind: "json" },
  backupsList: { id: "backups.list", method: "GET", path: "/servers/{server}/backups", permission: "resources.read", kind: "json" },
  backupsPlaces: { id: "backups.places", method: "GET", path: "/servers/{server}/backup-places", permission: "backups.manage", kind: "json" },
  backupsRun: { id: "backups.run", method: "POST", path: "/servers/{server}/backups/{id}/run", permission: "backups.manage", kind: "json" },
  backupsSearch: { id: "backups.search", method: "POST", path: "/servers/{server}/backup-places/{id}/search", permission: "destinations.manage", kind: "json" },
  backupsState: { id: "backups.state", method: "GET", path: "/servers/{server}/backup-state", permission: "resources.read", kind: "json" },
  backupsUpdate: { id: "backups.update", method: "PUT", path: "/servers/{server}/backups/{id}", permission: "backups.manage", kind: "json" },
  certificatesCreate: { id: "certificates.create", method: "POST", path: "/servers/{server}/certificates", permission: "domains.manage", kind: "json" },
  certificatesDelete: { id: "certificates.delete", method: "DELETE", path: "/servers/{server}/certificates/{id}", permission: "domains.manage", kind: "json" },
  certificatesList: { id: "certificates.list", method: "GET", path: "/servers/{server}/certificates", permission: "resources.read", kind: "json" },
  certificatesUpdate: { id: "certificates.update", method: "PUT", path: "/servers/{server}/certificates/{id}", permission: "domains.manage", kind: "json" },
  checksCreate: { id: "checks.create", method: "POST", path: "/servers/{server}/checks", permission: "checks.manage", kind: "json" },
  checksDelete: { id: "checks.delete", method: "DELETE", path: "/servers/{server}/checks/{id}", permission: "checks.manage", kind: "json" },
  checksHistory: { id: "checks.history", method: "GET", path: "/servers/{server}/checks/{id}/history", permission: "resources.read", kind: "json" },
  checksList: { id: "checks.list", method: "GET", path: "/servers/{server}/checks", permission: "resources.read", kind: "json" },
  checksTest: { id: "checks.test", method: "POST", path: "/servers/{server}/checks/test", permission: "checks.manage", kind: "json" },
  checksUpdate: { id: "checks.update", method: "PUT", path: "/servers/{server}/checks/{id}", permission: "checks.manage", kind: "json" },
  codeGet: { id: "code.get", method: "GET", path: "/servers/{server}/code/{hash}", permission: "resources.write", kind: "json" },
  codeRead: { id: "code.read", method: "GET", path: "/servers/{server}/code/{hash}/file", permission: "resources.write", kind: "json" },
  codeUpload: { id: "code.upload", method: "POST", path: "/servers/{server}/code", permission: "resources.write", kind: "json" },
  codeWrite: { id: "code.write", method: "POST", path: "/servers/{server}/code/files", permission: "resources.write", kind: "json" },
  containersCreate: { id: "containers.create", method: "POST", path: "/servers/{server}/containers", permission: "resources.write", kind: "json" },
  containersDelete: { id: "containers.delete", method: "DELETE", path: "/servers/{server}/containers/{id}", permission: "resources.write", kind: "json" },
  containersGet: { id: "containers.get", method: "GET", path: "/servers/{server}/containers/{id}", permission: "resources.read", kind: "json" },
  containersInspect: { id: "containers.inspect", method: "GET", path: "/servers/{server}/containers/{id}/inspect", permission: "secrets.read", kind: "json" },
  containersKill: { id: "containers.kill", method: "POST", path: "/servers/{server}/containers/{id}/kill", permission: "containers.run", kind: "json" },
  containersList: { id: "containers.list", method: "GET", path: "/servers/{server}/containers", permission: "resources.read", kind: "json" },
  containersLogs: { id: "containers.logs", method: "GET", path: "/servers/{server}/containers/{id}/logs", permission: "resources.read", kind: "stream" },
  containersPause: { id: "containers.pause", method: "POST", path: "/servers/{server}/containers/{id}/pause", permission: "containers.run", kind: "json" },
  containersRenew: { id: "containers.renew", method: "POST", path: "/servers/{server}/containers/{id}/renew", permission: "resources.write", kind: "json" },
  containersRestart: { id: "containers.restart", method: "POST", path: "/servers/{server}/containers/{id}/restart", permission: "containers.run", kind: "json" },
  containersStart: { id: "containers.start", method: "POST", path: "/servers/{server}/containers/{id}/start", permission: "containers.run", kind: "json" },
  containersStats: { id: "containers.stats", method: "GET", path: "/servers/{server}/containers/{id}/stats", permission: "resources.read", kind: "stream" },
  containersStop: { id: "containers.stop", method: "POST", path: "/servers/{server}/containers/{id}/stop", permission: "containers.run", kind: "json" },
  containersTerminal: { id: "containers.terminal", method: "GET", path: "/servers/{server}/containers/{id}/terminal", permission: "containers.exec", kind: "raw" },
  containersUnpause: { id: "containers.unpause", method: "POST", path: "/servers/{server}/containers/{id}/unpause", permission: "containers.run", kind: "json" },
  containersUpdate: { id: "containers.update", method: "PUT", path: "/servers/{server}/containers/{id}", permission: "resources.write", kind: "json" },
  containersUsage: { id: "containers.usage", method: "GET", path: "/servers/{server}/system/container-usage", permission: "resources.read", kind: "stream" },
  domainsCreate: { id: "domains.create", method: "POST", path: "/servers/{server}/domains", permission: "domains.manage", kind: "json" },
  domainsDelete: { id: "domains.delete", method: "DELETE", path: "/servers/{server}/domains/{id}", permission: "domains.manage", kind: "json" },
  domainsList: { id: "domains.list", method: "GET", path: "/servers/{server}/domains", permission: "resources.read", kind: "json" },
  domainsUpdate: { id: "domains.update", method: "PUT", path: "/servers/{server}/domains/{id}", permission: "domains.manage", kind: "json" },
  gitAccountsCreate: { id: "gitAccounts.create", method: "POST", path: "/git/accounts", permission: "git.manage", kind: "json" },
  gitAccountsDelete: { id: "gitAccounts.delete", method: "DELETE", path: "/git/accounts/{id}", permission: "git.manage", kind: "json" },
  gitAccountsList: { id: "gitAccounts.list", method: "GET", path: "/git/accounts", permission: "git.manage", kind: "json" },
  gitAccountsUpdate: { id: "gitAccounts.update", method: "PATCH", path: "/git/accounts/{id}", permission: "git.manage", kind: "json" },
  imagesDelete: { id: "images.delete", method: "DELETE", path: "/servers/{server}/images/{id}", permission: "resources.write", kind: "json" },
  imagesGet: { id: "images.get", method: "GET", path: "/servers/{server}/images/{id}", permission: "resources.read", kind: "json" },
  imagesList: { id: "images.list", method: "GET", path: "/servers/{server}/images", permission: "resources.read", kind: "json" },
  imagesPull: { id: "images.pull", method: "POST", path: "/servers/{server}/images/pull", permission: "resources.write", kind: "stream" },
  imagesTag: { id: "images.tag", method: "POST", path: "/servers/{server}/images/{id}/tags", permission: "resources.write", kind: "json" },
  metaContract: { id: "meta.contract", method: "GET", path: "/openapi.json", permission: "authenticated", kind: "json" },
  metaHealth: { id: "meta.health", method: "GET", path: "/health", permission: "public", kind: "json" },
  metaStatus: { id: "meta.status", method: "GET", path: "/status", permission: "public", kind: "json" },
  metaVersion: { id: "meta.version", method: "GET", path: "/version", permission: "authenticated", kind: "json" },
  networksConnect: { id: "networks.connect", method: "POST", path: "/servers/{server}/networks/{id}/containers", permission: "resources.write", kind: "json" },
  networksCreate: { id: "networks.create", method: "POST", path: "/servers/{server}/networks", permission: "resources.write", kind: "json" },
  networksDelete: { id: "networks.delete", method: "DELETE", path: "/servers/{server}/networks/{id}", permission: "resources.write", kind: "json" },
  networksDisconnect: { id: "networks.disconnect", method: "DELETE", path: "/servers/{server}/networks/{id}/containers/{container}", permission: "resources.write", kind: "json" },
  networksGet: { id: "networks.get", method: "GET", path: "/servers/{server}/networks/{id}", permission: "resources.read", kind: "json" },
  networksList: { id: "networks.list", method: "GET", path: "/servers/{server}/networks", permission: "resources.read", kind: "json" },
  notificationsCreate: { id: "notifications.create", method: "POST", path: "/notifications/channels", permission: "notifications.manage", kind: "json" },
  notificationsDelete: { id: "notifications.delete", method: "DELETE", path: "/notifications/channels/{id}", permission: "notifications.manage", kind: "json" },
  notificationsList: { id: "notifications.list", method: "GET", path: "/notifications/channels", permission: "notifications.manage", kind: "json" },
  notificationsTelegramChats: { id: "notifications.telegramChats", method: "POST", path: "/notifications/telegram/chats", permission: "notifications.manage", kind: "json" },
  notificationsTest: { id: "notifications.test", method: "POST", path: "/notifications/channels/{id}/test", permission: "notifications.manage", kind: "json" },
  notificationsTry: { id: "notifications.try", method: "POST", path: "/notifications/channels/test", permission: "notifications.manage", kind: "json" },
  notificationsUpdate: { id: "notifications.update", method: "PUT", path: "/notifications/channels/{id}", permission: "notifications.manage", kind: "json" },
  panelCheck: { id: "panel.check", method: "POST", path: "/panel/version/check", permission: "settings.manage", kind: "json" },
  panelUpdate: { id: "panel.update", method: "POST", path: "/panel/update", permission: "settings.manage", kind: "json" },
  panelVersion: { id: "panel.version", method: "GET", path: "/panel/version", permission: "settings.manage", kind: "json" },
  podsDelete: { id: "pods.delete", method: "DELETE", path: "/servers/{server}/pods/{name}", permission: "resources.write", kind: "json" },
  podsGet: { id: "pods.get", method: "GET", path: "/servers/{server}/pods/{name}", permission: "resources.read", kind: "json" },
  podsList: { id: "pods.list", method: "GET", path: "/servers/{server}/pods", permission: "resources.read", kind: "json" },
  podsRestart: { id: "pods.restart", method: "POST", path: "/servers/{server}/pods/{name}/restart", permission: "containers.run", kind: "json" },
  podsStart: { id: "pods.start", method: "POST", path: "/servers/{server}/pods/{name}/start", permission: "containers.run", kind: "json" },
  podsStop: { id: "pods.stop", method: "POST", path: "/servers/{server}/pods/{name}/stop", permission: "containers.run", kind: "json" },
  portsList: { id: "ports.list", method: "GET", path: "/servers/{server}/ports", permission: "resources.read", kind: "json" },
  projectsAdd: { id: "projects.add", method: "PUT", path: "/servers/{server}/projects/{project}/{kind}/{name}", permission: "resources.write", kind: "json" },
  projectsCreate: { id: "projects.create", method: "POST", path: "/servers/{server}/projects", permission: "resources.write", kind: "json" },
  projectsDelete: { id: "projects.delete", method: "DELETE", path: "/servers/{server}/projects/{project}", permission: "resources.write", kind: "json" },
  projectsGet: { id: "projects.get", method: "GET", path: "/servers/{server}/projects/{project}", permission: "resources.read", kind: "json" },
  projectsList: { id: "projects.list", method: "GET", path: "/servers/{server}/projects", permission: "resources.read", kind: "json" },
  projectsRemove: { id: "projects.remove", method: "DELETE", path: "/servers/{server}/projects/{project}/{kind}/{name}", permission: "resources.write", kind: "json" },
  projectsUpdate: { id: "projects.update", method: "PUT", path: "/servers/{server}/projects/{project}", permission: "resources.write", kind: "json" },
  proxyDelete: { id: "proxy.delete", method: "DELETE", path: "/servers/{server}/proxy", permission: "host.access", kind: "json" },
  proxyGet: { id: "proxy.get", method: "GET", path: "/servers/{server}/proxy", permission: "resources.read", kind: "json" },
  proxySet: { id: "proxy.set", method: "PUT", path: "/servers/{server}/proxy", permission: "host.access", kind: "json" },
  registriesCheck: { id: "registries.check", method: "POST", path: "/registries/check", permission: "registries.manage", kind: "json" },
  registriesCreate: { id: "registries.create", method: "POST", path: "/registries", permission: "registries.manage", kind: "json" },
  registriesDelete: { id: "registries.delete", method: "DELETE", path: "/registries/{id}", permission: "registries.manage", kind: "json" },
  registriesList: { id: "registries.list", method: "GET", path: "/registries", permission: "registries.manage", kind: "json" },
  registriesUpdate: { id: "registries.update", method: "PATCH", path: "/registries/{id}", permission: "registries.manage", kind: "json" },
  repositoriesAccounts: { id: "repositories.accounts", method: "GET", path: "/servers/{server}/repositories/accounts", permission: "resources.write", kind: "json" },
  repositoriesBranches: { id: "repositories.branches", method: "GET", path: "/servers/{server}/repositories/branches", permission: "resources.write", kind: "json" },
  repositoriesInspect: { id: "repositories.inspect", method: "POST", path: "/servers/{server}/repositories/inspect", permission: "resources.write", kind: "json" },
  repositoriesList: { id: "repositories.list", method: "GET", path: "/servers/{server}/repositories", permission: "resources.write", kind: "json" },
  rolesList: { id: "roles.list", method: "GET", path: "/roles", permission: "authenticated", kind: "json" },
  sandboxesClose: { id: "sandboxes.close", method: "DELETE", path: "/servers/{server}/sandboxes/{name}", permission: "sandboxes.use", kind: "json" },
  sandboxesGet: { id: "sandboxes.get", method: "GET", path: "/servers/{server}/sandboxes/{name}", permission: "sandboxes.use", kind: "json" },
  sandboxesList: { id: "sandboxes.list", method: "GET", path: "/servers/{server}/sandboxes", permission: "sandboxes.use", kind: "json" },
  sandboxesOpen: { id: "sandboxes.open", method: "POST", path: "/servers/{server}/sandboxes", permission: "sandboxes.use", kind: "json" },
  sandboxesOptions: { id: "sandboxes.options", method: "GET", path: "/servers/{server}/sandbox-options", permission: "sandboxes.use", kind: "json" },
  sandboxesRead: { id: "sandboxes.read", method: "GET", path: "/servers/{server}/sandboxes/{name}/files", permission: "sandboxes.use", kind: "json" },
  sandboxesRun: { id: "sandboxes.run", method: "POST", path: "/servers/{server}/sandboxes/{name}/run", permission: "sandboxes.use", kind: "json" },
  sandboxesWrite: { id: "sandboxes.write", method: "PUT", path: "/servers/{server}/sandboxes/{name}/files", permission: "sandboxes.use", kind: "json" },
  secondFactorConfirm: { id: "secondFactor.confirm", method: "POST", path: "/account/second-factor/confirm", permission: "authenticated", kind: "json" },
  secondFactorGet: { id: "secondFactor.get", method: "GET", path: "/account/second-factor", permission: "authenticated", kind: "json" },
  secondFactorRenewCodes: { id: "secondFactor.renewCodes", method: "POST", path: "/account/second-factor/codes", permission: "authenticated", kind: "json" },
  secondFactorStart: { id: "secondFactor.start", method: "POST", path: "/account/second-factor", permission: "authenticated", kind: "json" },
  secondFactorStop: { id: "secondFactor.stop", method: "POST", path: "/account/second-factor/stop", permission: "authenticated", kind: "json" },
  serversCheck: { id: "servers.check", method: "POST", path: "/servers/check", permission: "servers.manage", kind: "json" },
  serversConnect: { id: "servers.connect", method: "POST", path: "/servers/{server}/connect", permission: "servers.manage", kind: "json" },
  serversCreate: { id: "servers.create", method: "POST", path: "/servers", permission: "servers.manage", kind: "json" },
  serversDelete: { id: "servers.delete", method: "DELETE", path: "/servers/{server}", permission: "servers.manage", kind: "json" },
  serversFingerprint: { id: "servers.fingerprint", method: "GET", path: "/servers/{server}/fingerprint", permission: "servers.manage", kind: "json" },
  serversGet: { id: "servers.get", method: "GET", path: "/servers/{server}", permission: "resources.read", kind: "json" },
  serversInstallEngine: { id: "servers.installEngine", method: "POST", path: "/servers/{server}/engine", permission: "servers.manage", kind: "json" },
  serversKey: { id: "servers.key", method: "GET", path: "/servers/key", permission: "servers.manage", kind: "json" },
  serversList: { id: "servers.list", method: "GET", path: "/servers", permission: "authenticated", kind: "json" },
  serversOverview: { id: "servers.overview", method: "GET", path: "/servers/overview", permission: "authenticated", kind: "json" },
  serversRenewKey: { id: "servers.renewKey", method: "POST", path: "/servers/key", permission: "servers.manage", kind: "json" },
  serversRestart: { id: "servers.restart", method: "POST", path: "/servers/{server}/restart", permission: "servers.restart", kind: "json" },
  serversTerminal: { id: "servers.terminal", method: "GET", path: "/servers/{server}/terminal", permission: "host.access", kind: "raw" },
  serversUpdate: { id: "servers.update", method: "PATCH", path: "/servers/{server}", permission: "servers.manage", kind: "json" },
  serversUsage: { id: "servers.usage", method: "GET", path: "/servers/{server}/usage", permission: "resources.read", kind: "json" },
  setupCreate: { id: "setup.create", method: "POST", path: "/setup", permission: "public", kind: "json" },
  stacksCancel: { id: "stacks.cancel", method: "POST", path: "/servers/{server}/stacks/{name}/cancel", permission: "resources.write", kind: "json" },
  stacksCheck: { id: "stacks.check", method: "POST", path: "/servers/{server}/stacks/check", permission: "resources.write", kind: "json" },
  stacksCreate: { id: "stacks.create", method: "POST", path: "/servers/{server}/stacks", permission: "resources.write", kind: "json" },
  stacksDelete: { id: "stacks.delete", method: "DELETE", path: "/servers/{server}/stacks/{name}", permission: "resources.write", kind: "json" },
  stacksDeploy: { id: "stacks.deploy", method: "POST", path: "/servers/{server}/stacks/{name}/deploy", permission: "resources.write", kind: "json" },
  stacksGet: { id: "stacks.get", method: "GET", path: "/servers/{server}/stacks/{name}", permission: "resources.read", kind: "json" },
  stacksList: { id: "stacks.list", method: "GET", path: "/servers/{server}/stacks", permission: "resources.read", kind: "json" },
  stacksLog: { id: "stacks.log", method: "GET", path: "/servers/{server}/stacks/{name}/releases/{number}/log", permission: "secrets.read", kind: "stream" },
  stacksProgress: { id: "stacks.progress", method: "GET", path: "/servers/{server}/stacks/{name}/progress", permission: "resources.read", kind: "stream" },
  stacksReleases: { id: "stacks.releases", method: "GET", path: "/servers/{server}/stacks/{name}/releases", permission: "resources.read", kind: "json" },
  stacksRenew: { id: "stacks.renew", method: "POST", path: "/servers/{server}/stacks/{name}/renew", permission: "resources.write", kind: "json" },
  stacksRestart: { id: "stacks.restart", method: "POST", path: "/servers/{server}/stacks/{name}/restart", permission: "containers.run", kind: "json" },
  stacksRollback: { id: "stacks.rollback", method: "POST", path: "/servers/{server}/stacks/{name}/releases/{number}/rollback", permission: "resources.write", kind: "json" },
  stacksSetWebhook: { id: "stacks.setWebhook", method: "PUT", path: "/servers/{server}/stacks/{name}/webhook", permission: "resources.write", kind: "json" },
  stacksSource: { id: "stacks.source", method: "GET", path: "/servers/{server}/stacks/{name}/source", permission: "secrets.read", kind: "json" },
  stacksStart: { id: "stacks.start", method: "POST", path: "/servers/{server}/stacks/{name}/start", permission: "containers.run", kind: "json" },
  stacksStop: { id: "stacks.stop", method: "POST", path: "/servers/{server}/stacks/{name}/stop", permission: "containers.run", kind: "json" },
  stacksUpdate: { id: "stacks.update", method: "PUT", path: "/servers/{server}/stacks/{name}", permission: "resources.write", kind: "json" },
  stacksWebhook: { id: "stacks.webhook", method: "GET", path: "/servers/{server}/stacks/{name}/webhook", permission: "secrets.read", kind: "json" },
  systemDiskUsage: { id: "system.diskUsage", method: "GET", path: "/servers/{server}/system/disk-usage", permission: "resources.read", kind: "json" },
  systemEvents: { id: "system.events", method: "GET", path: "/servers/{server}/system/events", permission: "resources.read", kind: "stream" },
  systemInfo: { id: "system.info", method: "GET", path: "/servers/{server}/system/info", permission: "resources.read", kind: "json" },
  systemMetrics: { id: "system.metrics", method: "GET", path: "/servers/{server}/system/metrics", permission: "resources.read", kind: "stream" },
  systemOverview: { id: "system.overview", method: "GET", path: "/servers/{server}/system/overview", permission: "resources.read", kind: "json" },
  systemPrune: { id: "system.prune", method: "POST", path: "/servers/{server}/system/prune", permission: "system.prune", kind: "json" },
  templatesCreate: { id: "templates.create", method: "POST", path: "/templates", permission: "templates.manage", kind: "json" },
  templatesDelete: { id: "templates.delete", method: "DELETE", path: "/templates/{id}", permission: "templates.manage", kind: "json" },
  templatesGet: { id: "templates.get", method: "GET", path: "/templates/{id}", permission: "secrets.read", kind: "json" },
  templatesList: { id: "templates.list", method: "GET", path: "/templates", permission: "resources.read", kind: "json" },
  templatesUpdate: { id: "templates.update", method: "PUT", path: "/templates/{id}", permission: "templates.manage", kind: "json" },
  tokensCreate: { id: "tokens.create", method: "POST", path: "/account/tokens", permission: "authenticated", kind: "json" },
  tokensDelete: { id: "tokens.delete", method: "DELETE", path: "/account/tokens/{id}", permission: "authenticated", kind: "json" },
  tokensList: { id: "tokens.list", method: "GET", path: "/account/tokens", permission: "authenticated", kind: "json" },
  updatesCheck: { id: "updates.check", method: "POST", path: "/servers/{server}/updates/check", permission: "resources.write", kind: "json" },
  updatesList: { id: "updates.list", method: "GET", path: "/servers/{server}/updates", permission: "resources.read", kind: "json" },
  usersCreate: { id: "users.create", method: "POST", path: "/users", permission: "users.manage", kind: "json" },
  usersDelete: { id: "users.delete", method: "DELETE", path: "/users/{id}", permission: "users.manage", kind: "json" },
  usersDeleteToken: { id: "users.deleteToken", method: "DELETE", path: "/users/{id}/tokens/{token}", permission: "users.manage", kind: "json" },
  usersGet: { id: "users.get", method: "GET", path: "/users/{id}", permission: "users.manage", kind: "json" },
  usersList: { id: "users.list", method: "GET", path: "/users", permission: "users.manage", kind: "json" },
  usersResetSecondFactor: { id: "users.resetSecondFactor", method: "DELETE", path: "/users/{id}/second-factor", permission: "users.manage", kind: "json" },
  usersSetPassword: { id: "users.setPassword", method: "POST", path: "/users/{id}/password", permission: "users.manage", kind: "json" },
  usersTokens: { id: "users.tokens", method: "GET", path: "/users/{id}/tokens", permission: "users.manage", kind: "json" },
  usersUpdate: { id: "users.update", method: "PATCH", path: "/users/{id}", permission: "users.manage", kind: "json" },
  volumesCreate: { id: "volumes.create", method: "POST", path: "/servers/{server}/volumes", permission: "resources.write", kind: "json" },
  volumesDelete: { id: "volumes.delete", method: "DELETE", path: "/servers/{server}/volumes/{name}", permission: "resources.write", kind: "json" },
  volumesDownload: { id: "volumes.download", method: "GET", path: "/servers/{server}/volumes/{name}/download", permission: "containers.exec", kind: "file" },
  volumesFile: { id: "volumes.file", method: "GET", path: "/servers/{server}/volumes/{name}/file", permission: "containers.exec", kind: "json" },
  volumesFiles: { id: "volumes.files", method: "GET", path: "/servers/{server}/volumes/{name}/files", permission: "containers.exec", kind: "json" },
  volumesGet: { id: "volumes.get", method: "GET", path: "/servers/{server}/volumes/{name}", permission: "resources.read", kind: "json" },
  volumesList: { id: "volumes.list", method: "GET", path: "/servers/{server}/volumes", permission: "resources.read", kind: "json" },
  volumesSizes: { id: "volumes.sizes", method: "GET", path: "/servers/{server}/system/volume-sizes", permission: "resources.read", kind: "json" },
  webhooksReceive: { id: "webhooks.receive", method: "POST", path: "/hooks/git/{key}", permission: "public", kind: "json" },
} as const;
