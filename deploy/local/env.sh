# Settings of the local server. Use with: source deploy/local/env.sh
# These are the public passwords of deploy/local/compose.yaml, for this computer only.
export PODSTORY_NAMESPACES=payments,orders,incidents
export PODSTORY_DATABASE_URL=postgres://podstory:podstory-local@127.0.0.1:5433/podstory
export PODSTORY_OIDC_ISSUER=http://localhost:8180/realms/podstory
export PODSTORY_OIDC_CLIENT_ID=podstory
export PODSTORY_OIDC_CLIENT_SECRET=podstory-local-secret
# The user "adam"
export PODSTORY_ADMIN_SUBJECTS=00000000-0000-4000-8000-000000000001
export PODSTORY_WEB_DIR=web/dist/app/browser
