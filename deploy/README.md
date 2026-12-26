# Deployment and Operations

OpenDeploy is distributed as a Docker image that mounts the Docker socket of the host. See [ADR 0007](../docs/adr/0007-distribution-as-a-container.md).

The image and its installation procedure are not implemented yet.

Before publishing deployment instructions, document and verify:

- Supported environments, prerequisites and resource requirements.
- Installation and configuration from a clean environment.
- Environment variables and secret management.
- Network exposure, authentication and service health checks.
- Persistent storage, backups and tested restoration.
- Upgrade, migration and rollback procedures.
- Troubleshooting and operational limitations.

Use documented, reproducible procedures. Do not commit real secrets, access production without authorization, or execute destructive operations without explicit approval.

Do not claim that a deployment method is supported until it has been implemented and verified.
