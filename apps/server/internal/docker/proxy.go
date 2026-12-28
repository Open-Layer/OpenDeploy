package docker

import (
	"context"
	"errors"
)

// ProxyName is the name of the container of the proxy, of its network and of
// its volume. There is one on each server.
const ProxyName = "opendeploy-proxy"

// ProxyImage is the proxy, by its digest: nobody can give the name to another
// image. See docs/adr/0013-domains-and-certificates.md.
const ProxyImage = "caddy:2.11.9@sha256:ba5419d52b77fc3e52d78418342ed27f009d9d36dbae790d12a5dfbbde1b4ab7"

const (
	// ProxyData is the folder of the proxy where its volume is.
	ProxyData = "/data"
	// ProxyFiles is the one with the files of the panel.
	ProxyFiles = ProxyData + "/opendeploy"
	// ProxyAdmin is where the proxy receives its configuration, as Caddy writes
	// an address. It is a socket in the memory of the container: whoever shares
	// a network with the proxy does not reach it.
	ProxyAdmin = "unix//tmp/admin.sock"
)

// ErrProxyConfig says that the proxy does not accept its configuration. It
// goes on with the one that it had.
var ErrProxyConfig = errors.New("docker: the proxy does not accept its configuration")

// Proxy is what the panel needs to have a proxy on a server: a container that
// receives what comes from outside, and sends it to the applications.
type Proxy interface {
	// Proxy describes the one of the server. Without one, it is ErrNotFound.
	Proxy(ctx context.Context) (ProxyStatus, error)
	// SetProxy makes the proxy be as somebody describes it. It creates it,
	// starts it and changes its networks and its configuration, only as much
	// as it needs.
	SetProxy(ctx context.Context, spec ProxySpec) error
	// RemoveProxy deletes it. Its volume, with the certificates, stays.
	RemoveProxy(ctx context.Context) error
	// ProxyFile reads a small file of the volume of the proxy.
	ProxyFile(ctx context.Context, path string) ([]byte, error)
	// ProxyPlaces finds where the proxy has to send the requests for some
	// applications. The answer has one place for each target, in their order.
	ProxyPlaces(ctx context.Context, targets []ProxyTarget) ([]ProxyPlace, error)
	// ReservePorts keeps some ports of the server for the proxy, also while it
	// does not run: without AllowHostAccess, a container that publishes one of
	// them fails with a HostAccessError.
	ReservePorts(ports []uint16)
}

// ProxySpec is how the proxy of a server has to be.
type ProxySpec struct {
	// Address is the one of the server where it listens, or empty for all.
	Address   string
	HTTPPort  uint16
	HTTPSPort uint16
	// Networks are the ones of the applications.
	Networks []string
	// Config is its whole configuration, in the JSON of Caddy. Files are others
	// that it names, by their name in ProxyFiles. One that changes needs another
	// name.
	Config []byte
	Files  map[string][]byte
}

// ProxyStatus is how the proxy of a server is.
type ProxyStatus struct {
	ID      string
	State   string
	Version string
	// Networks are the ones where it is, besides its own.
	Networks []string
}

// ProxyTarget is an application that receives requests from the proxy: a
// service of a stack, a container or the panel.
type ProxyTarget struct {
	Stack     string
	Service   string
	Container string
	Panel     bool
}

// Why the proxy cannot reach an application.
const (
	// PlaceMissing says that no container is the target.
	PlaceMissing = "missing"
	// PlaceStopped says that none of them runs.
	PlaceStopped = "stopped"
	// PlaceNoNetwork says that it is in no network where the proxy can enter,
	// as with the one of the server.
	PlaceNoNetwork = "no_network"
)

// ProxyPlaceProblems lists why the proxy cannot reach an application.
var ProxyPlaceProblems = []string{PlaceMissing, PlaceStopped, PlaceNoNetwork}

// ProxyPlace is where an application is.
type ProxyPlace struct {
	// Problem is one of the constants that start with Place, or empty.
	Problem string
	// Networks are where the proxy has to be, and Hosts how it calls each
	// container from there: a name or an address.
	Networks []string
	Hosts    []string
	// Access is what gives the application access to the server, and Self says
	// that it is the panel.
	Access []string
	Self   bool
	// Containers are the identifiers of its containers.
	Containers []string
}
