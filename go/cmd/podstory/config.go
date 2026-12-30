package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/sreevedvp/podstory/go/core"
)

// config comes from PODSTORY_* environment variables.
type config struct {
	Address     string
	Namespaces  []string
	KubeContext string
	KubeAs      string
	WebDir      string
}

func loadConfig(env func(string) string) (config, error) {
	c := config{
		Address:     env("PODSTORY_ADDRESS"),
		Namespaces:  fields(env("PODSTORY_NAMESPACES")),
		KubeContext: env("PODSTORY_KUBE_CONTEXT"),
		KubeAs:      env("PODSTORY_KUBE_AS"),
		WebDir:      env("PODSTORY_WEB_DIR"),
	}
	if c.Address == "" {
		c.Address = "127.0.0.1:8080"
	}
	if len(c.Namespaces) == 0 {
		return config{}, errors.New("PODSTORY_NAMESPACES must list at least one namespace")
	}
	for _, namespace := range c.Namespaces {
		if !core.ValidNamespace(namespace) {
			return config{}, fmt.Errorf("PODSTORY_NAMESPACES: %q is not a namespace name", namespace)
		}
	}
	return c, nil
}

func fields(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
}
