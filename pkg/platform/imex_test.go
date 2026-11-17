// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"encoding/json"
	"testing"

	trainerv1alpha1 "github.com/kubeflow/trainer/v2/pkg/apis/trainer/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil"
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
			Dependencies []imexDependency       `json:"dependencies"`
		}
		out := []override{}
		for i := range overrides {
			deps, projectErr := projectIMEXDependencies(overrides[i].Dependencies)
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

// imexDependency is a rendered dependency as far as host-managed IMEX changes
// it.
type imexDependency struct {
	Kind           string              `json:"kind"`
	Name           string              `json:"name"`
	NumNodes       int32               `json:"numNodes,omitempty"`
	ReplicatedJobs []imexReplicatedJob `json:"replicatedJobs,omitempty"`
}

type imexReplicatedJob struct {
	Name             string              `json:"name"`
	CDIAnnotation    string              `json:"cdiAnnotation,omitempty"`
	RuntimeClassName string              `json:"runtimeClassName,omitempty"`
	PodClaims        []string            `json:"podClaims,omitempty"`
	ContainerClaims  map[string][]string `json:"containerClaims,omitempty"`
}

// projectIMEXDependencies keeps the ComputeDomains, and the TrainingRuntimes
// with their replicated jobs that set the IMEX CDI annotation, a runtime class
// or a resource claim, in rendered order.
func projectIMEXDependencies(deps []nvcrev1alpha1.DependencySpec) ([]imexDependency, error) {
	out := []imexDependency{}
	for i := range deps {
		var typeMeta struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Spec struct {
				NumNodes int32 `json:"numNodes"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(deps[i].Raw, &typeMeta); err != nil {
			return nil, err
		}
		switch typeMeta.Kind {
		case "ComputeDomain":
			out = append(out, imexDependency{
				Kind: typeMeta.Kind, Name: typeMeta.Metadata.Name, NumNodes: typeMeta.Spec.NumNodes,
			})
		case trainerv1alpha1.TrainingRuntimeKind:
			var rt trainerv1alpha1.TrainingRuntime
			if err := json.Unmarshal(deps[i].Raw, &rt); err != nil {
				return nil, err
			}
			dep := imexDependency{Kind: typeMeta.Kind, Name: rt.Name}
			for _, rj := range rt.Spec.Template.Spec.ReplicatedJobs {
				pod := rj.Template.Spec.Template
				job := imexReplicatedJob{Name: rj.Name, CDIAnnotation: pod.Annotations["cdi.k8s.io/imex"]}
				if pod.Spec.RuntimeClassName != nil {
					job.RuntimeClassName = *pod.Spec.RuntimeClassName
				}
				for _, claim := range pod.Spec.ResourceClaims {
					job.PodClaims = append(job.PodClaims, claim.Name)
				}
				for _, c := range pod.Spec.Containers {
					for _, claim := range c.Resources.Claims {
						if job.ContainerClaims == nil {
							job.ContainerClaims = map[string][]string{}
						}
						job.ContainerClaims[c.Name] = append(job.ContainerClaims[c.Name], claim.Name)
					}
				}
				if job.CDIAnnotation != "" || job.RuntimeClassName != "" ||
					len(job.PodClaims) > 0 || len(job.ContainerClaims) > 0 {
					dep.ReplicatedJobs = append(dep.ReplicatedJobs, job)
				}
			}
			if len(dep.ReplicatedJobs) > 0 {
				out = append(out, dep)
			}
		}
	}
	return out, nil
}
