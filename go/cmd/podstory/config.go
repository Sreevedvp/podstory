package main

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/sreevedvp/podstory/go/core"
)

// config comes from PODSTORY_* environment variables.
type config struct {
	Address       string
	PublicURL     string
	Namespaces    []string
	DatabaseURL   string
	Issuer        string
	ClientID      string
	ClientSecret  string
	AdminSubjects []string
	KubeContext   string
	KubeAs        string
	WebDir        string
}

func loadConfig(env func(string) string) (config, error) {
	c := config{
		Address:       env("PODSTORY_ADDRESS"),
		PublicURL:     env("PODSTORY_PUBLIC_URL"),
		Namespaces:    fields(env("PODSTORY_NAMESPACES")),
		DatabaseURL:   env("PODSTORY_DATABASE_URL"),
		Issuer:        env("PODSTORY_OIDC_ISSUER"),
		ClientID:      env("PODSTORY_OIDC_CLIENT_ID"),
		ClientSecret:  env("PODSTORY_OIDC_CLIENT_SECRET"),
		AdminSubjects: fields(env("PODSTORY_ADMIN_SUBJECTS")),
		KubeContext:   env("PODSTORY_KUBE_CONTEXT"),
		KubeAs:        env("PODSTORY_KUBE_AS"),
		WebDir:        env("PODSTORY_WEB_DIR"),
	}
	if c.Address == "" {
		c.Address = "127.0.0.1:8080"
	}
	if c.PublicURL == "" {
		c.PublicURL = "http://localhost:8080"
	}
	for name, value := range map[string]string{
		"PODSTORY_DATABASE_URL":   c.DatabaseURL,
		"PODSTORY_OIDC_ISSUER":    c.Issuer,
		"PODSTORY_OIDC_CLIENT_ID": c.ClientID,
	} {
		if value == "" {
			return config{}, fmt.Errorf("%s is required", name)
		}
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

// requireLoopback keeps the server on this computer until grants exist in phase 6.
func requireLoopback(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("without grants, PodStory only listens on localhost")
	}
	return nil
}
