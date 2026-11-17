// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil/imex"
)

func TestDetectIMEXMode(t *testing.T) {
	host := map[string]string{IMEXModeLabel: IMEXModeHost}
	node := func(labels map[string]string) corev1.Node { return corev1.Node{Labels: labels} }
	for _, tc := range []struct {
		name  string
		nodes []corev1.Node
		want  string
	}{
		{"no nodes", nil, ""},
		{"all labelled", []corev1.Node{node(host), node(host)}, IMEXModeHost},
		{"one unlabelled", []corev1.Node{node(host), node(nil)}, ""},
		{"other value", []corev1.Node{node(map[string]string{IMEXModeLabel: "dra"})}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectIMEXMode(tc.nodes); got != tc.want {
				t.Errorf("DetectIMEXMode = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestBuildOverridesIMEXMode renders the WorkloadRun platform overrides with
// and without host-managed IMEX and records, per override, only what the mode
// changes: the ComputeDomain, and the CDI annotation, runtime class and
// resource claims of each TrainingRuntime replicated job. In host mode no
// ComputeDomain and no compute-domain claim may remain, including in the
// GB300 RoCE override that declares the channel claim again.
func TestBuildOverridesIMEXMode(t *testing.T) {
	p := &testutil.TestCaseParser{
		Subdir:         "build-overrides-imex",
		ExpectedSuffix: testutil.SuffixJSON,
	}
	p.TestDir(t, func(tc *testutil.TestCase) error {
		var cfg OverrideConfig
		if err := yaml.Unmarshal([]byte(tc.Inputs["input.yaml"]), &cfg); err != nil {
			return err
		}
		overrides, err := buildOverridesRecovered(cfg)
		if err != nil {
			return err
		}

		type override struct {
			When         nvcrev1alpha1.WhenSpec `json:"when"`
			Dependencies []imex.Dependency      `json:"dependencies"`
		}
		out := []override{}
		for i := range overrides {
			deps, projectErr := imex.Project(overrides[i].Dependencies)
			if projectErr != nil {
				return projectErr
			}
			if len(deps) > 0 {
				out = append(out, override{When: overrides[i].When, Dependencies: deps})
			}
		}
		b, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		tc.Actual = string(b) + "\n"
		return nil
	})
}
