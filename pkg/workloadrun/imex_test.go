// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package workloadrun

import (
	"bytes"
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/catalog"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/controller"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil/imex"
)

// TestBuildWorkflowSpecIMEXMode pins that the IMEX mode passed to
// BuildWorkflowSpecForFabric reaches the platform overrides the WorkloadRun
// preview prints: in host mode the GB200/GB300 override carries the CDI
// annotation and the nvidia runtime class instead of a ComputeDomain and its
// claim. Each case records, per override, only what the mode changes.
// TestDryRunIMEXNote covers where the dry-run gets the mode from.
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
			Dependencies []imex.Dependency      `json:"dependencies"`
		}
		out := []override{}
		for i := range spec.Overrides {
			deps, projectErr := imex.Project(spec.Overrides[i].Dependencies)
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

// TestDryRunIMEXNote pins what "workloadrun render --dry-run" does with the
// nodes it discovers: the WorkloadRun controller's detection (DetectIMEX), the
// spec built with its mode and resolved against the nodes, and the
// controller's IMEXModeDetection note on stderr only where the resolved spec
// renders a ComputeDomain: a partly labelled GB300 target, but not an H100 one
// or an unlabelled one.
func TestDryRunIMEXNote(t *testing.T) {
	p := testutil.TestCaseParser{
		Subdir:         "dry-run-imex-mode",
		ExpectedSuffix: testutil.SuffixJSON,
	}
	p.TestDir(t, func(tc *testutil.TestCase) error {
		var input struct {
			Nodes []corev1.Node `json:"nodes"`
		}
		if err := yaml.Unmarshal([]byte(tc.Inputs["input.yaml"]), &input); err != nil {
			return err
		}
		run := &nvcrev1alpha1.WorkloadRun{Spec: nvcrev1alpha1.WorkloadRunSpec{
			Image:    "nvcr.io/nvidia/pytorch:24.01-py3",
			NumNodes: 2,
			Framework: nvcrev1alpha1.FrameworkSpec{
				Torch: &nvcrev1alpha1.TorchFramework{Script: "/workspace/train.py"},
			},
		}}
		run.Name = "wr-imex"
		gpuArch := controller.DetectGPUArchitecture(input.Nodes)
		platformName := controller.DetectPlatform(input.Nodes)
		d := controller.DetectIMEX(input.Nodes)
		spec, err := BuildWorkflowSpecForFabric(run, catalog.GPUDefaults(gpuArch, platformName).GpusPerNode, 0,
			controller.DefaultEnableMNNVL(gpuArch), controller.FrameworkTorch, controller.FabricResolution{}, d.Mode)
		if err != nil {
			return err
		}
		orch := &nvcrev1alpha1.OrchestrationStatus{DetectedPlatform: platformName, DetectedGPUArchitecture: gpuArch}
		if _, err := controller.ApplyOverridesWithTracking(spec,
			controller.BuildOverrideContext(spec, orch, input.Nodes, "")); err != nil {
			return err
		}
		spec.Overrides = nil
		var stderr bytes.Buffer
		dryRunIMEXNote(&stderr, d, spec)
		b, err := json.MarshalIndent(struct {
			Mode   string `json:"mode"`
			Stderr string `json:"stderr,omitempty"`
		}{Mode: d.Mode, Stderr: stderr.String()}, "", "  ")
		if err != nil {
			return err
		}
		tc.Actual = string(b) + "\n"
		return nil
	})
}
