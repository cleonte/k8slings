package exercises

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
)

// Availability is what this machine can run: whether the k8slings cluster is
// there and healthy, and how many nodes it has.
type Availability struct {
	Cluster bool
	Nodes   int
	// Helm says that helm can render charts here: it is installed, and this is
	// not Windows (chart exercises are Linux and macOS only for now).
	Helm bool
	// Addons says, for every add-on of the registry, whether it is installed and
	// ready. An add-on that is not in the map is not known to this build.
	Addons map[string]bool
}

// SkipReason says why the exercise cannot run on this machine, or is empty if
// it can. Manifest exercises always run.
func (e Exercise) SkipReason(av Availability) string {
	_, reason := e.skip(av)
	return reason
}

// MissingAddons lists the add-ons that keep the exercise from running while
// everything else it needs is there (the cluster, the nodes): the ones it
// requires that this build knows and that are not installed and ready. The
// answer to "what do I install to run it?". Nil when the cause is something
// else, or nothing.
func (e Exercise) MissingAddons(av Availability) []string {
	missing, _ := e.skip(av)
	return missing
}

// skip is SkipReason and MissingAddons in one place, so they cannot disagree.
func (e Exercise) skip(av Availability) (missing []string, reason string) {
	switch e.Mode {
	case ModeCluster, ModeFix:
		if !av.Cluster {
			return nil, "needs the cluster: run `k8slings cluster up`"
		}
	case ModeChart:
		if !av.Helm {
			return nil, HelmSkipReason()
		}
	case ModeQuery:
		if !e.Offline && !av.Cluster {
			return nil, "needs the cluster: run `k8slings cluster up`"
		}
	}
	for _, need := range e.Requires {
		if need == "multinode" && av.Nodes < 3 {
			return nil, "needs several nodes: run `k8slings cluster down`, then `k8slings cluster up` without --single"
		}
	}
	var unknownName string
	for _, need := range e.Requires {
		if need == "multinode" {
			continue
		}
		ready, known := av.Addons[need]
		switch {
		case !known:
			if unknownName == "" {
				unknownName = need
			}
		case !ready:
			missing = append(missing, need)
		}
	}
	switch {
	case len(missing) > 0:
		return missing, fmt.Sprintf("needs the %s add-on: run `k8slings cluster addon install %s`", missing[0], strings.Join(missing, " "))
	case unknownName != "":
		return nil, fmt.Sprintf("needs the %s add-on, which is not available yet", unknownName)
	}
	return nil, ""
}

// HelmSkipReason is what a chart exercise says when it cannot run here.
func HelmSkipReason() string {
	if runtime.GOOS == "windows" {
		return "needs helm, and chart exercises run on Linux and macOS only for now"
	}
	return "needs helm: install it (https://helm.sh/docs/intro/install/), then run it again"
}

// Progress counts the exercises that are done and the exercises there are.
func Progress(infoFile string) (done, total int, err error) {
	all, err := List(infoFile)
	if err != nil {
		return 0, 0, err
	}
	for _, e := range all {
		if e.State() == Done {
			done++
		}
	}
	return done, len(all), nil
}

// Skipped returns the exercises that cannot run here.
func Skipped(infoFile string, av Availability) ([]Exercise, error) {
	all, err := List(infoFile)
	if err != nil {
		return nil, err
	}
	var skipped []Exercise
	for _, e := range all {
		if e.SkipReason(av) != "" {
			skipped = append(skipped, e)
		}
	}
	return skipped, nil
}

// SkippedForAddons says how many of the skipped exercises are skipped only for
// want of an add-on, and which add-ons would run them (sorted, once each).
func SkippedForAddons(skipped []Exercise, av Availability) (count int, names []string) {
	for _, e := range skipped {
		if m := e.MissingAddons(av); len(m) > 0 {
			count++
			for _, n := range m {
				if !slices.Contains(names, n) {
					names = append(names, n)
				}
			}
		}
	}
	slices.Sort(names)
	return count, names
}

// TopicProgress is how far the learner is in one topic.
type TopicProgress struct {
	Topic       string
	Done, Total int
}

// ProgressByTopic returns the progress of every topic, in manifest order.
func ProgressByTopic(infoFile string) ([]TopicProgress, error) {
	all, err := List(infoFile)
	if err != nil {
		return nil, err
	}
	var out []TopicProgress
	for _, e := range all {
		if len(out) == 0 || out[len(out)-1].Topic != e.Topic {
			out = append(out, TopicProgress{Topic: e.Topic})
		}
		last := &out[len(out)-1]
		last.Total++
		if e.State() == Done {
			last.Done++
		}
	}
	return out, nil
}
