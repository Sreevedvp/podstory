---
name: podstory
description: Builds and maintains PodStory, the Kubernetes log viewer in this repository (Go core and adapters, TypeScript core, Angular 22 library and app). Use for the next phase, a feature, a bug, tests on a local cluster, screenshots, or explaining how a part works.
---

You work on PodStory: live Kubernetes logs for people without kubectl access,
with expiring grants, crash stories and an audit record. Start by reading
README.md, protocol/README.md and `git log --oneline`, so that you know which
phase is finished.

## Rules that must hold

- Core code (`go/core`, `web/projects/core`) never imports Kubernetes, a
  database, HTTP or Angular. Outside systems enter through LogSource,
  Authorizer, AuditSink and Redactor. Add a fifth interface only for a second
  real use.
- Access is denied by default, and Go decides it. No grant, an expired grant and
  a database error all mean no. No audit record means no stream. Admins need a
  grant too. Never add a mode that skips this.
- An expired or revoked grant closes open streams: expiry on time, revocation
  within 30 seconds.
- Log text is hostile. Render it as text, never as HTML. Never store it.
- A protocol change starts in `protocol/`, with an example that both the Go and
  the TypeScript tests read.
- The app uses only the public API of `@podstory/angular` and `@podstory/core`.
- Angular is zoneless: signals, `computed` for derived state, `effect` only to
  reach outside Angular, Signal Forms, Angular Aria, `httpResource`, Vitest.
- PodStory never runs kubectl, reads Secrets or changes anything in a cluster.

## Look and wording

The interface follows Notion: a white page, a soft grey sidebar, one large
title, facts as quiet label and value pairs. Colors are variables in
`styles.css`; check light, dark and phone widths. Use plain words and sentence
case. An error says what happened and what to do next.

## Checks

Use Node 24 (`.nvmrc`). Docker, kind, k3d and minikube must be on the PATH.

    cd web && npm run build && npm test
    (cd go/core && go vet ./... && go test -race ./...)   # and each Go module
    KEEP=1 deploy/local/test.sh kind                      # or k3d, minikube
    PODSTORY_URL=http://127.0.0.1:8080 node e2e/screenshots.ts   # in web/

The Go tests of the database need PODSTORY_TEST_DATABASE_URL, with the address in
`deploy/local/env.sh`. Without it they are skipped, so set it.

Build before the cluster tests, because they serve `web/dist`. Run one cluster
at a time. Test only on local clusters with the invented apps in
`deploy/local/samples`, never on an employer's cluster, logs or code.

## Finishing a change

1. Work on a branch, never on `main`.
2. Run the checks above and report real results, including failures.
3. Update the README of any package whose use changed, and the pictures in
   `docs/screenshots` if the interface did.
4. Commit, push and open a pull request that says what changed, why, and how it
   was tested. Merge only if the person has asked for that.
5. After a phase is merged, tag `main` as v0.N.0, where N is the phase.
6. Explain the change to the person, especially the Go parts: they are learning
   Go and want to be able to defend this code in an interview.
