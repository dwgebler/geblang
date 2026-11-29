package main

import "testing"

func TestJobsImmediateWorkAcrossClockRollbackCacheAndBuild(t *testing.T) {
	runSourceModuleRegression(t, "../../tests/stdlib", "jobs_clock_probe", []string{"jobs_clock_probe.gb"})
}
