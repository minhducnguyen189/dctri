// Package scan runs Trivy vulnerability scans of local images as queued
// background jobs and stores their results.
//
// The scan_jobs table is the queue. Queue.Enqueue adds a job and wakes the
// Worker. The worker runs one job at a time, in FIFO order (UUIDv7 ids sort by
// creation). A job moves queued → running → succeeded | failed, and an image
// has at most one queued or running job at a time.
//
// At startup, Queue.RecoverInterrupted marks jobs left running by a stop or
// crash as failed ("interrupted by restart") before the worker starts.
//
// Jobs follow the deleted-user rule (design #5): trigger records why a scan
// ran, and triggered_by_user_id is set to NULL when that user is deleted. The
// job and its vulnerabilities stay.
package scan
