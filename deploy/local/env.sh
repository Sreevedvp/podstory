# Settings of the local server. Use with: source deploy/local/env.sh
# These are the public passwords of deploy/local/compose.yaml, for this computer only.
export PODSTORY_NAMESPACES=payments,orders,incidents
export PODSTORY_DATABASE_URL=postgres://podstory:podstory-local@127.0.0.1:5433/podstory
export PODSTORY_OIDC_ISSUER=http://localhost:5556/dex
export PODSTORY_OIDC_CLIENT_ID=podstory
export PODSTORY_OIDC_CLIENT_SECRET=podstory-local-secret
# The user "adam". Dex makes the subject from the user ID and the kind of login.
export PODSTORY_ADMIN_SUBJECTS=CiQwMDAwMDAwMC0wMDAwLTQwMDAtODAwMC0wMDAwMDAwMDAwMDESBWxvY2Fs
export PODSTORY_WEB_DIR=web/dist/app/browser
