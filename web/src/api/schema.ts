// Code generated from the declarations of the API. DO NOT EDIT.
// Change the operations in internal/api and run "make generate".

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

/** The parameters, the body and the result of each operation. */
export interface Operations {
  /** Says whether the panel works. */
  metaHealth: {
    path: Record<string, never>;
    query: Record<string, never>;
    body: undefined;
    result: Health;
  };
}

/** The permission that an operation can need. */
export type OperationPermission = "public";

/** How to call each operation. */
export const operations = {
  metaHealth: { id: "meta.health", method: "GET", path: "/health", permission: "public", kind: "json" },
} as const;
