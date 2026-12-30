// Package core decides who may read which logs and carries those logs safely.
//
// It knows nothing about Kubernetes, databases or HTTP. Those enter through four
// interfaces: LogSource, Authorizer, AuditSink and Redactor.
package core
