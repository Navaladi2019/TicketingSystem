package workerguard

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
)

// WorkerRelease counts the releases of nava-worker that a later one must be able
// to tell apart (ADR-012-E5 E5-4). Raise it when workers learn something that a
// switch may turn on only once every worker knows it. 1 is ADR-012's release N:
// workers that run AI steps.
const WorkerRelease = 1

// workerIdentity finds the release in an identity that WorkerIdentity built.
var workerIdentity = regexp.MustCompile(`^nava-worker/r([1-9][0-9]{0,8})@`)

// WorkerIdentity is the Temporal identity of this process:
// nava-worker/r<release>@<pid>@<host>. Temporal shows it in the list of a task
// queue's pollers.
func WorkerIdentity() string {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return fmt.Sprintf("nava-worker/r%d@%d@%s", WorkerRelease, os.Getpid(), host)
}

// WorkerReleaseOf reads the release from a poller's identity. ok is false if it
// has none: a worker from before release N, or something else.
func WorkerReleaseOf(identity string) (release int, ok bool) {
	m := workerIdentity.FindStringSubmatch(identity)
	if m == nil {
		return 0, false
	}
	release, err := strconv.Atoi(m[1])
	return release, err == nil
}
