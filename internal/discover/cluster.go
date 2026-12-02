package discover

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// Kubectl runs kubectl with args and returns its stdout.
type Kubectl func(ctx context.Context, args ...string) ([]byte, error)

// Cluster is what kubectl tells about the current (or the given) context.
type Cluster struct {
	Context      string
	Distribution string
	Kubelet      string
	NodesErr     error // the API server did not answer
	Namespace    bool  // namespace fluyo exists
}

// ClusterInfo reads the context, one node and namespace fluyo. kubectlCtx overrides the current
// context when set. All calls are reads (get --raw); the caller keeps kubectl's cache elsewhere.
func ClusterInfo(ctx context.Context, kubectl Kubectl, kubectlCtx string) (Cluster, error) {
	c := Cluster{Context: kubectlCtx}
	if c.Context == "" {
		out, err := kubectl(ctx, "config", "current-context")
		if err != nil {
			return c, errors.New("no current context")
		}
		c.Context = strings.TrimSpace(string(out))
	}
	k := func(args ...string) ([]byte, error) {
		return kubectl(ctx, append([]string{"--context", c.Context, "--request-timeout=2s"}, args...)...)
	}
	out, err := k("get", "--raw", "/api/v1/nodes?limit=1")
	if err != nil {
		c.NodesErr = err
		c.Distribution = Distribution(c.Context, "", "")
		return c, nil
	}
	var nodes struct {
		Items []struct {
			Spec   struct{ ProviderID string }
			Status struct {
				NodeInfo struct{ KubeletVersion string }
			}
		}
	}
	_ = json.Unmarshal(out, &nodes)
	var provider string
	if len(nodes.Items) > 0 {
		provider, c.Kubelet = nodes.Items[0].Spec.ProviderID, nodes.Items[0].Status.NodeInfo.KubeletVersion
	}
	c.Distribution = Distribution(c.Context, provider, c.Kubelet)
	_, err = k("get", "--raw", "/api/v1/namespaces/fluyo")
	c.Namespace = err == nil
	return c, nil
}

var providers = []struct{ prefix, name string }{
	{"aws://", "AWS"}, {"gce://", "Google Cloud"}, {"azure://", "Azure"},
	{"hcloud://", "Hetzner Cloud"}, {"scaleway://", "Scaleway"}, {"openstack://", "OpenStack"},
	{"digitalocean://", "DigitalOcean"}, {"kind://", "kind"}, {"k3s://", "k3s"},
}

// Distribution guesses the cluster's distribution from the context name and the first node.
func Distribution(context, providerID, kubelet string) string {
	switch {
	case context == "rancher-desktop":
		return "Rancher Desktop"
	case strings.HasPrefix(context, "kind-"):
		return "kind"
	case strings.HasPrefix(context, "k3d-"):
		return "k3s"
	}
	for _, p := range providers {
		if strings.HasPrefix(providerID, p.prefix) {
			return p.name
		}
	}
	if strings.Contains(kubelet, "+k3s") {
		return "k3s"
	}
	return "unknown"
}
