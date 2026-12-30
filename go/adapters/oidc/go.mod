module github.com/sreevedvp/podstory/go/adapters/oidc

go 1.27.0

require (
	github.com/coreos/go-oidc/v3 v3.22.0
	github.com/sreevedvp/podstory/go/adapters/httpapi v0.0.0
	github.com/sreevedvp/podstory/go/core v0.0.0
	golang.org/x/oauth2 v0.38.0
)

require (
	github.com/coder/websocket v1.8.17 // indirect
	github.com/go-jose/go-jose/v4 v4.1.8 // indirect
)

replace github.com/sreevedvp/podstory/go/core => ../../core

replace github.com/sreevedvp/podstory/go/adapters/httpapi => ../httpapi
