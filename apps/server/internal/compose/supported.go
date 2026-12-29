package compose

import (
	"fmt"
	"slices"
	"strings"
)

// supported lists the fields of a Compose file that the panel applies. A star
// is any name, and the last part of a line includes everything below it.
//
// What is not here is an error, and never something that the panel ignores.
// So a field that a new version of the parser learns, as one that reads a
// file, is refused until somebody adds it. See docs/adr/0009-docker-compose.md.
var supported = fieldTree(supportedFields)

// supportedWithBuilds are the ones of a stack with a repository. An option that
// is not here, as a secret or the network of the host, is an error.
var supportedWithBuilds = fieldTree(supportedFields + `
services.*.build.context
services.*.build.dockerfile
services.*.build.target
services.*.build.args
`)

const supportedFields = `
name
services.*.cap_add
services.*.cap_drop
services.*.cgroup
services.*.command
services.*.configs.source
services.*.configs.target
services.*.configs.uid
services.*.configs.gid
services.*.configs.mode
services.*.container_name
services.*.cpu_shares
services.*.cpus
services.*.cpuset
services.*.depends_on.*.condition
services.*.depends_on.*.required
services.*.depends_on.*.restart
services.*.deploy.mode
services.*.deploy.replicas
services.*.deploy.resources.limits.cpus
services.*.deploy.resources.limits.memory
services.*.deploy.resources.limits.pids
services.*.deploy.resources.reservations.memory
services.*.deploy.restart_policy.condition
services.*.deploy.restart_policy.max_attempts
services.*.devices.source
services.*.devices.target
services.*.devices.permissions
services.*.dns
services.*.dns_opt
services.*.dns_search
services.*.domainname
services.*.entrypoint
services.*.env_file.path
services.*.env_file.required
services.*.environment
services.*.expose
services.*.extra_hosts
services.*.group_add
services.*.healthcheck.disable
services.*.healthcheck.interval
services.*.healthcheck.retries
services.*.healthcheck.start_interval
services.*.healthcheck.start_period
services.*.healthcheck.test
services.*.healthcheck.timeout
services.*.hostname
services.*.image
services.*.init
services.*.ipc
services.*.labels
services.*.logging.driver
services.*.logging.options
services.*.mem_limit
services.*.mem_reservation
services.*.memswap_limit
services.*.network_mode
services.*.networks.*.aliases
services.*.networks.*.ipv4_address
services.*.networks.*.ipv6_address
services.*.networks.*.priority
services.*.pid
services.*.pids_limit
services.*.ports.app_protocol
services.*.ports.host_ip
services.*.ports.mode
services.*.ports.name
services.*.ports.protocol
services.*.ports.published
services.*.ports.target
services.*.privileged
services.*.profiles
services.*.pull_policy
services.*.read_only
services.*.restart
services.*.scale
services.*.secrets.source
services.*.secrets.target
services.*.secrets.uid
services.*.secrets.gid
services.*.secrets.mode
services.*.security_opt
services.*.shm_size
services.*.stdin_open
services.*.stop_grace_period
services.*.stop_signal
services.*.sysctls
services.*.tmpfs
services.*.tty
services.*.ulimits
services.*.user
services.*.userns_mode
services.*.uts
services.*.volumes.type
services.*.volumes.source
services.*.volumes.target
services.*.volumes.read_only
services.*.volumes.bind.create_host_path
services.*.volumes.bind.propagation
services.*.volumes.volume.nocopy
services.*.volumes.volume.subpath
services.*.volumes.tmpfs.size
services.*.volumes.tmpfs.mode
services.*.working_dir
networks.*.attachable
networks.*.driver
networks.*.driver_opts
networks.*.enable_ipv6
networks.*.external
networks.*.internal
networks.*.ipam.config.gateway
networks.*.ipam.config.ip_range
networks.*.ipam.config.subnet
networks.*.labels
networks.*.name
volumes.*.driver
volumes.*.driver_opts
volumes.*.external
volumes.*.labels
volumes.*.name
configs.*.content
configs.*.environment
configs.*.name
secrets.*.environment
secrets.*.name
`

// branch has the fields that can go below another one. One without any
// accepts everything.
type branch map[string]branch

func fieldTree(lines string) branch {
	root := branch{}
	for line := range strings.FieldsSeq(lines) {
		at := root
		for part := range strings.SplitSeq(line, ".") {
			if at[part] == nil {
				at[part] = branch{}
			}
			at = at[part]
		}
	}
	return root
}

// unsupported returns the fields of a file that are not in a branch.
func unsupported(value any, allowed branch, path string) []Problem {
	if len(allowed) == 0 {
		return nil
	}
	var problems []Problem
	switch value := value.(type) {
	case map[string]any:
		names := make([]string, 0, len(value))
		for name := range value {
			names = append(names, name)
		}
		slices.Sort(names)
		_, any := allowed["*"]
		for _, name := range names {
			// These are notes for other programs. Where a person chooses the
			// names, as in the services, they are names as any other.
			if strings.HasPrefix(name, "x-") && !any {
				continue
			}
			field := name
			if path != "" {
				field = path + "." + name
			}
			next, known := allowed[name]
			if !known {
				next, known = allowed["*"]
			}
			if !known {
				problems = append(problems, Problem{Field: field, Code: CodeUnsupported, Detail: "the panel does not support this field"})
				continue
			}
			problems = append(problems, unsupported(value[name], next, field)...)
		}
	case []any:
		for i, item := range value {
			problems = append(problems, unsupported(item, allowed, fmt.Sprintf("%s[%d]", path, i))...)
		}
	}
	return problems
}
