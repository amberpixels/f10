// Package services runs a project's declared services, such as its web app,
// and finds the servers started outside it. Each service runs under a
// wrapper process of its own (Exec), detached from whoever asked for the
// start, so the daemon is only one of its callers and may come and go.
package services
