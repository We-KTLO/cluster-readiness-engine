// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package imex projects rendered dependencies onto the fields host-managed IMEX
// changes, for the golden tests of the catalog, platform and CLI paths.
package imex

import (
	"encoding/json"

	trainerv1alpha1 "github.com/kubeflow/trainer/v2/pkg/apis/trainer/v1alpha1"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
)

// cdiAnnotation is the pod annotation host mode adds.
const cdiAnnotation = "cdi.k8s.io/imex"

// Dependency is a rendered dependency as far as host-managed IMEX changes it.
type Dependency struct {
	Kind           string          `json:"kind"`
	Name           string          `json:"name"`
	NumNodes       int32           `json:"numNodes,omitempty"`
	ReplicatedJobs []ReplicatedJob `json:"replicatedJobs,omitempty"`
}

// ReplicatedJob is a TrainingRuntime replicated job's pod as far as
// host-managed IMEX changes it.
type ReplicatedJob struct {
	Name             string              `json:"name"`
	CDIAnnotation    string              `json:"cdiAnnotation,omitempty"`
	RuntimeClassName string              `json:"runtimeClassName,omitempty"`
	PodClaims        []string            `json:"podClaims,omitempty"`
	ContainerClaims  map[string][]string `json:"containerClaims,omitempty"`
}

// Project keeps the ComputeDomains, and the TrainingRuntimes with their
// replicated jobs that set the IMEX CDI annotation, a runtime class or a
// resource claim, in rendered order.
func Project(deps []nvcrev1alpha1.DependencySpec) ([]Dependency, error) {
	out := []Dependency{}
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
			out = append(out, Dependency{
				Kind: typeMeta.Kind, Name: typeMeta.Metadata.Name, NumNodes: typeMeta.Spec.NumNodes,
			})
		case trainerv1alpha1.TrainingRuntimeKind:
			dep, err := projectRuntime(deps[i].Raw)
			if err != nil {
				return nil, err
			}
			if len(dep.ReplicatedJobs) > 0 {
				out = append(out, dep)
			}
		}
	}
	return out, nil
}

func projectRuntime(raw []byte) (Dependency, error) {
	var rt trainerv1alpha1.TrainingRuntime
	if err := json.Unmarshal(raw, &rt); err != nil {
		return Dependency{}, err
	}
	dep := Dependency{Kind: trainerv1alpha1.TrainingRuntimeKind, Name: rt.Name}
	for _, rj := range rt.Spec.Template.Spec.ReplicatedJobs {
		pod := rj.Template.Spec.Template
		job := ReplicatedJob{Name: rj.Name, CDIAnnotation: pod.Annotations[cdiAnnotation]}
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
	return dep, nil
}
