package kube

import (
	"errors"
	"fmt"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// ClientOptions select a cluster when the server runs outside one.
type ClientOptions struct {
	// Context is the kubeconfig context. It has to be named, so that PodStory
	// never reads whichever cluster happens to be selected.
	Context string
	// Impersonate acts as another account, such as the server's own service
	// account, to test its permissions.
	Impersonate string
}

// NewClient connects with the pod's service account, or with a kubeconfig
// context if one is named.
func NewClient(options ClientOptions) (kubernetes.Interface, error) {
	config, err := restConfig(options)
	if err != nil {
		return nil, err
	}
	config.UserAgent = "podstory"
	config.Timeout = 0
	config.Impersonate.UserName = options.Impersonate
	return kubernetes.NewForConfig(config)
}

func restConfig(options ClientOptions) (*rest.Config, error) {
	if options.Context != "" {
		return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
			clientcmd.NewDefaultClientConfigLoadingRules(),
			&clientcmd.ConfigOverrides{CurrentContext: options.Context},
		).ClientConfig()
	}
	config, err := rest.InClusterConfig()
	if errors.Is(err, rest.ErrNotInCluster) {
		return nil, fmt.Errorf("outside a cluster, name a kubeconfig context: %w", err)
	}
	return config, err
}
