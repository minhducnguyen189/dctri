// Package registry lists the tags of public image repositories (story 016).
//
// It reads registries anonymously with the OCI distribution API and talks
// only to Docker Hub, ghcr.io and quay.io. Tag lists are cached in memory
// (Cache), and Classify splits a list into upgrade candidates relative to the
// tag an image is on.
package registry
