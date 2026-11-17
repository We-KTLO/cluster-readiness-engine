// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package workloadrun

import (
	"encoding/json"
	"testing"

	trainerv1alpha1 "github.com/kubeflow/trainer/v2/pkg/apis/trainer/v1alpha1"
	"sigs.k8s.io/yaml"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/controller"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil"
)

// TestBuildWorkflowSpecIMEXMode pins that the IMEX mode "workloadrun render
// --dry-run" detects on the discovered nodes reaches the platform overrides
// the preview prints: in host mode the GB200/GB300 override carries the CDI
// annotation and the nvidia runtime class instead of a ComputeDomain and its
// claim. Each case records, per override, only what the mode changes.
func TestBuildWorkflowSpecIMEXMode(t *testing.T) {
	p := testutil.TestCaseParser{
		Subdir:         "build-workflow-spec-imex",
		ExpectedSuffix: testutil.SuffixJSON,
	}
	p.TestDir(t, func(tc *testutil.TestCase) error {
		// json tags, as in TestBuildWorkflowSpec: sigs.k8s.io/yaml ignores yaml tags.
		var input struct {
			Run           nvcrev1alpha1.WorkloadRun `json:"run"`
			GpusPerNode   int32                     `json:"gpusPerNode"`
			EnableMNNVL   bool                      `json:"enableMNNVL"`
			FrameworkType string                    `json:"frameworkType"`
			IMEXMode      string                    `json:"imexMode"`
		}
		if err := yaml.Unmarshal([]byte(tc.Inputs["input.yaml"]), &input); err != nil {
			return err
		}
		spec, err := BuildWorkflowSpecForFabric(&input.Run, input.GpusPerNode, 0, input.EnableMNNVL,
			input.FrameworkType, controller.FabricResolution{}, input.IMEXMode)
		if err != nil {
			return err
		}

		type override struct {
			When         nvcrev1alpha1.WhenSpec `json:"when"`
			Dependencies []wrIMEXDependency     `json:"dependencies"`
		}
		out := []override{}
		for i := range spec.Overrides {
			deps, projectErr := projectWRIMEX(spec.Overrides[i].Dependencies)
			if projectErr != nil {
				return projectErr
			}
			if len(deps) > 0 {
				out = append(out, override{When: spec.Overrides[i].When, Dependencies: deps})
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

// wrIMEXDependency is a rendered dependency as far as host-managed IMEX
// changes it.
type wrIMEXDependency struct {
	Kind           string            `json:"kind"`
	Name           string            `json:"name"`
	NumNodes       int32             `json:"numNodes,omitempty"`
	ReplicatedJobs []wrIMEXPodFields `json:"replicatedJobs,omitempty"`
}

type wrIMEXPodFields struct {
	Name             string              `json:"name"`
	CDIAnnotation    string              `json:"cdiAnnotation,omitempty"`
	RuntimeClassName string              `json:"runtimeClassName,omitempty"`
	PodClaims        []string            `json:"podClaims,omitempty"`
	ContainerClaims  map[string][]string `json:"containerClaims,omitempty"`
}

// projectWRIMEX keeps the ComputeDomains, and the TrainingRuntimes with their
// replicated jobs that set the IMEX CDI annotation, a runtime class or a
// resource claim, in rendered order.
func projectWRIMEX(deps []nvcrev1alpha1.DependencySpec) ([]wrIMEXDependency, error) {
	out := []wrIMEXDependency{}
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
			out = append(out, wrIMEXDependency{
				Kind: typeMeta.Kind, Name: typeMeta.Metadata.Name, NumNodes: typeMeta.Spec.NumNodes,
			})
		case trainerv1alpha1.TrainingRuntimeKind:
			var rt trainerv1alpha1.TrainingRuntime
			if err := json.Unmarshal(deps[i].Raw, &rt); err != nil {
				return nil, err
			}
			dep := wrIMEXDependency{Kind: typeMeta.Kind, Name: rt.Name}
			for _, rj := range rt.Spec.Template.Spec.ReplicatedJobs {
				pod := rj.Template.Spec.Template
				job := wrIMEXPodFields{Name: rj.Name, CDIAnnotation: pod.Annotations["cdi.k8s.io/imex"]}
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
