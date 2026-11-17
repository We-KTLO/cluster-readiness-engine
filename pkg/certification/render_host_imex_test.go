// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package certification

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	trainerv1alpha1 "github.com/kubeflow/trainer/v2/pkg/apis/trainer/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil"
)

// TestCertificationRenderHostIMEX covers host-managed IMEX through the CLI.
// A dry-run case renders against the nodes it lists, as runCertificationRender
// does after discovery: when every node carries
// nvcre.nvidia.com/imex-mode=host, the GB200/GB300 categories render no
// ComputeDomain and no compute-domain claim and carry the CDI annotation and
// the nvidia runtime class instead, single-node categories included. One
// unlabelled node keeps the ComputeDomain path, and so does offline render,
// which has no nodes. Each case records only what the mode changes.
func TestCertificationRenderHostIMEX(t *testing.T) {
	p := testutil.TestCaseParser{
		Subdir:         "certification-render-host-imex",
		ExpectedSuffix: testutil.SuffixJSON,
	}
	p.TestDir(t, func(tc *testutil.TestCase) error {
		var cfg struct {
			DryRun bool `json:"dryRun"`
			// Nodes are the discovered target nodes a dry-run case renders for.
			Nodes []corev1.Node `json:"nodes"`
		}
		if err := yaml.Unmarshal([]byte(tc.Inputs["input.yaml"]), &cfg); err != nil {
			return err
		}
		certPath := filepath.Join(tc.T.TempDir(), "certification.yaml")
		if err := os.WriteFile(certPath, []byte(tc.Inputs["input_certification.yaml"]), 0o644); err != nil {
			return err
		}
		cert, err := readCertification(certPath)
		if err != nil {
			return err
		}

		var stderr bytes.Buffer
		var workflows []nvcrev1alpha1.Workflow
		if cfg.DryRun {
			ctx := context.Background()
			reader := &renderNADReader{}
			fabric, fabricErr := resolveDryRunFabric(ctx, reader, cert, cfg.Nodes, "", &stderr)
			if fabricErr != nil {
				return fabricErr
			}
			workflows, err = renderDryRun(ctx, cert, cfg.Nodes, "", "", nil, "", fabric, reader, "default", &stderr)
		} else {
			workflows, err = renderOffline(cert, "", "", &stderr)
		}
		if err != nil {
			return err
		}

		type workflow struct {
			Workflow     string               `json:"workflow"`
			Dependencies []hostIMEXDependency `json:"dependencies"`
		}
		out := make([]workflow, 0, len(workflows))
		for i := range workflows {
			deps, projectErr := projectHostIMEX(workflows[i].Spec.Dependencies)
			if projectErr != nil {
				return projectErr
			}
			out = append(out, workflow{Workflow: workflows[i].Name, Dependencies: deps})
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		tc.Actual = string(data) + "\n"
		return nil
	})
}

// hostIMEXDependency is a resolved dependency as far as host-managed IMEX
// changes it.
type hostIMEXDependency struct {
	Kind           string                  `json:"kind"`
	Name           string                  `json:"name"`
	NumNodes       int32                   `json:"numNodes,omitempty"`
	ReplicatedJobs []hostIMEXReplicatedJob `json:"replicatedJobs,omitempty"`
}

type hostIMEXReplicatedJob struct {
	Name             string              `json:"name"`
	CDIAnnotation    string              `json:"cdiAnnotation,omitempty"`
	RuntimeClassName string              `json:"runtimeClassName,omitempty"`
	PodClaims        []string            `json:"podClaims,omitempty"`
	ContainerClaims  map[string][]string `json:"containerClaims,omitempty"`
}

// projectHostIMEX keeps the ComputeDomains, and the TrainingRuntimes with
// their replicated jobs that set the IMEX CDI annotation, a runtime class or a
// resource claim, in rendered order.
func projectHostIMEX(deps []nvcrev1alpha1.DependencySpec) ([]hostIMEXDependency, error) {
	out := []hostIMEXDependency{}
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
			out = append(out, hostIMEXDependency{
				Kind: typeMeta.Kind, Name: typeMeta.Metadata.Name, NumNodes: typeMeta.Spec.NumNodes,
			})
		case trainerv1alpha1.TrainingRuntimeKind:
			var rt trainerv1alpha1.TrainingRuntime
			if err := json.Unmarshal(deps[i].Raw, &rt); err != nil {
				return nil, err
			}
			dep := hostIMEXDependency{Kind: typeMeta.Kind, Name: rt.Name}
			for _, rj := range rt.Spec.Template.Spec.ReplicatedJobs {
				pod := rj.Template.Spec.Template
				job := hostIMEXReplicatedJob{Name: rj.Name, CDIAnnotation: pod.Annotations["cdi.k8s.io/imex"]}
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
