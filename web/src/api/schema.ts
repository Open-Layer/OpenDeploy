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
export type OperationPermission = "authenticated" | "public" | "users.manage";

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
  usersCreate: { id: "users.create", method: "POST", path: "/users", permission: "users.manage", kind: "json" },
  usersDelete: { id: "users.delete", method: "DELETE", path: "/users/{id}", permission: "users.manage", kind: "json" },
  usersGet: { id: "users.get", method: "GET", path: "/users/{id}", permission: "users.manage", kind: "json" },
  usersList: { id: "users.list", method: "GET", path: "/users", permission: "users.manage", kind: "json" },
  usersSetPassword: { id: "users.setPassword", method: "POST", path: "/users/{id}/password", permission: "users.manage", kind: "json" },
  usersUpdate: { id: "users.update", method: "PATCH", path: "/users/{id}", permission: "users.manage", kind: "json" },
} as const;
