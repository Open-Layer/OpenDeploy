// Code generated from the declarations of the API. DO NOT EDIT.
// Change the operations in internal/api and run "make generate".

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

export interface DiskUsage {
  buildCache: ResourceUsage;
  containers: ResourceUsage;
  images: ResourceUsage;
  volumes: ResourceUsage;
}

export interface EngineComponent {
  name: string;
  version: string;
}

export interface EngineEvent {
  /** What happened: create, start, die, pull, destroy... The action of an exec comes without its command, which can hold a secret. */
  action: string;
  /** The exit code of a container that stopped. Empty for the rest. */
  exitCode: string;
  id: string;
  /** The image of a container. Empty for the rest. */
  image: string;
  /** Empty when it has no name. */
  name: string;
  time: string;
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
  runtimes: string[];
  securityOptions: string[];
  storageDriver: string;
  version: string;
  /** What Docker reports about its own configuration. */
  warnings: string[];
}

export interface FieldError {
  /** A stable identifier of what is wrong, as "required" or "too_long". */
  code: string;
  /** An explanation in English. */
  detail?: string;
  /** The name of the parameter, or the path of the field in the body. */
  field: string;
}

export interface Health {
  /** Always "ok". A panel that does not work answers with a problem. */
  status: "ok";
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
  /** Null in the first sample, and where the system does not report it. */
  cpu: HostCPU | null;
  /** Null where the system does not report it. */
  load: HostLoad | null;
  /** Null where the system does not report it. */
  memory: HostMemory | null;
  /** Null where the system does not report it. */
  storage: HostStorage | null;
  time: string;
  /** Zero when it is unknown. */
  uptimeSeconds: number;
}

export interface HostStorage {
  available: number;
  total: number;
  used: number;
}

export interface LoginRequest {
  password: string;
  username: string;
}

export interface NewPassword {
  /** 12 to 128 characters. */
  password: string;
}

export interface NewUser {
  displayName?: string;
  /** 12 to 128 characters. */
  password: string;
  role: "admin" | "operator" | "viewer";
  /** 3 to 32 characters: lower case letters, digits, dots, dashes and underscores. */
  username: string;
}

export interface Overview {
  /** Null when Docker does not answer. */
  docker: ResourceCounts | null;
  /** The last sample of the server. */
  host: HostSample;
}

export interface PasswordChange {
  currentPassword: string;
  /** 12 to 128 characters. */
  newPassword: string;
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

export interface Session {
  /** The language that the user chose. Empty means the one of the browser. */
  locale: "" | "en" | "es";
  /** What the role of the user can do. The interface uses it to hide what the user cannot use, and the server checks every request anyway. */
  permissions: string[];
  theme: "light" | "dark" | "system";
  user: User;
}

export interface SetupRequest {
  displayName?: string;
  /** 12 to 128 characters. */
  password: string;
  /** The setup token that the panel wrote to its log. */
  token: string;
  /** 3 to 32 characters: lower case letters, digits, dots, dashes and underscores. */
  username: string;
}

export interface Status {
  /** True while the panel has no users. The first administrator is created with the setup token of the log of the panel. */
  setupRequired: boolean;
}

export interface User {
  createdAt: string;
  /** A disabled user cannot log in. */
  disabled: boolean;
  /** The name that the interface shows. It can be empty. */
  displayName: string;
  id: number;
  /** Null when the user never logged in. */
  lastLoginAt: string | null;
  role: "admin" | "operator" | "viewer";
  /** The name to log in with. It is unique, in lower case. */
  username: string;
}

export interface UserUpdate {
  disabled?: boolean;
  displayName?: string;
  role?: "admin" | "operator" | "viewer";
}

/** The parameters, the body and the result of each operation. */
export interface Operations {
  /** Changes the password of the user of the session. */
  accountChangePassword: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: PasswordChange;
    result: void;
  };
  /** Changes the name and the preferences of the user of the session. */
  accountUpdate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: AccountUpdate;
    result: Session;
  };
  /** Starts a session with a username and a password. */
  authLogin: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: LoginRequest;
    result: Session;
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
  /** Returns the roles of the panel and what each one can do. */
  rolesList: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: AccessModel;
  };
  /** Creates the first administrator. */
  setupCreate: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: SetupRequest;
    result: Session;
  };
  /** Returns the space that the resources of Docker use. */
  systemDiskUsage: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: DiskUsage;
  };
  /** Follows what happens in Docker. */
  systemEvents: {
    path: Record<string, never>;
    query: {
      /** Sends first the events after this moment that Docker still remembers. Without it, the stream only has the new events. */
      since?: string;
    };
    body: undefined;
    result: EngineEvent;
  };
  /** Describes Docker Engine and the server that it runs on. */
  systemInfo: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: EngineInfo;
  };
  /** Follows the processor, the memory and the storage of the server. */
  systemMetrics: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: HostSample;
  };
  /** Returns the state of the server and the counts of Docker. */
  systemOverview: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Overview;
  };
  /** Deletes unused resources. */
  systemPrune: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: PruneRequest;
    result: PruneReport;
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
  /** Changes the name, the role or the state of a user. */
  usersUpdate: {
    path: {
      /** The identifier of the user. */
      id: number;
    };
    query: Record<string, never>;
    body: UserUpdate;
    result: User;
  };
}

/** The permission that an operation can need. */
export type OperationPermission = "authenticated" | "public" | "resources.read" | "system.prune" | "users.manage";

/** The values of permissions that the API uses, in its order. */
export const permissions = ["resources.read", "secrets.read", "resources.write", "containers.run", "containers.exec", "host.access", "system.prune", "registries.manage", "users.manage", "settings.manage"] as const;
export type Permission = (typeof permissions)[number];

/** The values of roles that the API uses, in its order. */
export const roles = ["admin", "operator", "viewer"] as const;
export type Role = (typeof roles)[number];

/** How to call each operation. */
export const operations = {
  accountChangePassword: { id: "account.changePassword", method: "POST", path: "/account/password", permission: "authenticated", kind: "json" },
  accountUpdate: { id: "account.update", method: "PATCH", path: "/account", permission: "authenticated", kind: "json" },
  authLogin: { id: "auth.login", method: "POST", path: "/auth/login", permission: "public", kind: "json" },
  authLogout: { id: "auth.logout", method: "POST", path: "/auth/logout", permission: "authenticated", kind: "json" },
  authSession: { id: "auth.session", method: "GET", path: "/auth/session", permission: "authenticated", kind: "json" },
  metaHealth: { id: "meta.health", method: "GET", path: "/health", permission: "public", kind: "json" },
  metaStatus: { id: "meta.status", method: "GET", path: "/status", permission: "public", kind: "json" },
  rolesList: { id: "roles.list", method: "GET", path: "/roles", permission: "authenticated", kind: "json" },
  setupCreate: { id: "setup.create", method: "POST", path: "/setup", permission: "public", kind: "json" },
  systemDiskUsage: { id: "system.diskUsage", method: "GET", path: "/system/disk-usage", permission: "resources.read", kind: "json" },
  systemEvents: { id: "system.events", method: "GET", path: "/system/events", permission: "resources.read", kind: "stream" },
  systemInfo: { id: "system.info", method: "GET", path: "/system/info", permission: "resources.read", kind: "json" },
  systemMetrics: { id: "system.metrics", method: "GET", path: "/system/metrics", permission: "resources.read", kind: "stream" },
  systemOverview: { id: "system.overview", method: "GET", path: "/system/overview", permission: "resources.read", kind: "json" },
  systemPrune: { id: "system.prune", method: "POST", path: "/system/prune", permission: "system.prune", kind: "json" },
  usersCreate: { id: "users.create", method: "POST", path: "/users", permission: "users.manage", kind: "json" },
  usersDelete: { id: "users.delete", method: "DELETE", path: "/users/{id}", permission: "users.manage", kind: "json" },
  usersGet: { id: "users.get", method: "GET", path: "/users/{id}", permission: "users.manage", kind: "json" },
  usersList: { id: "users.list", method: "GET", path: "/users", permission: "users.manage", kind: "json" },
  usersSetPassword: { id: "users.setPassword", method: "POST", path: "/users/{id}/password", permission: "users.manage", kind: "json" },
  usersUpdate: { id: "users.update", method: "PATCH", path: "/users/{id}", permission: "users.manage", kind: "json" },
} as const;
