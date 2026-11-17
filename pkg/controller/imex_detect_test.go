// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"encoding/json"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/catalog"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil"
)

// TestDetectIMEX pins the node set host-managed IMEX is detected on (the
// majority GPU architecture's nodes, which both controllers and both dry-run
// renders share) and when a refusal is reported: a partly labelled GB200/GB300
// target, or one with a node labelled with another value. A target with no
// node carrying the label, or of another architecture, is not a refusal. A
// case that names a category also records RefusedFor on that category's
// resolved spec, as the Certification controller builds it: only a category
// that renders a ComputeDomain gets the event.
func TestDetectIMEX(t *testing.T) {
	p := testutil.TestCaseParser{
		Subdir:         "detect-imex",
		ExpectedSuffix: testutil.SuffixJSON,
	}
	p.TestDir(t, func(tc *testutil.TestCase) error {
		var input struct {
			Nodes    []corev1.Node                      `json:"nodes"`
			Category *nvcrev1alpha1.CertificateCategory `json:"category"`
		}
		if err := yaml.Unmarshal([]byte(tc.Inputs["input.yaml"]), &input); err != nil {
			return err
		}
		d := DetectIMEX(input.Nodes)
		out := struct {
			Mode       string   `json:"mode"`
			Considered int      `json:"considered"`
			Labelled   int      `json:"labelled"`
			NotHost    []string `json:"notHost"`
			Refused    bool     `json:"refused"`
			Message    string   `json:"message,omitempty"`
			RefusedFor *bool    `json:"refusedFor,omitempty"`
		}{Mode: d.Mode, Considered: d.Considered, Labelled: d.Labelled, NotHost: d.NotHost, Refused: d.Refused()}
		if out.Refused {
			out.Message = d.Message()
		}
		if input.Category != nil {
			refusedFor, err := imexRefusedForCategory(d, *input.Category, input.Nodes)
			if err != nil {
				return err
			}
			out.RefusedFor = &refusedFor
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		tc.Actual = string(data) + "\n"
		return nil
	})
}

// imexRefusedForCategory builds the category's resolved spec on the nodes as
// the Certification controller does, with the mode d detected, and reports
// RefusedFor on it.
func imexRefusedForCategory(d IMEXDetection, category nvcrev1alpha1.CertificateCategory, nodes []corev1.Node) (bool, error) {
	entry := catalog.Lookup(category.Domain, category.Variant)
	if entry == nil {
		return false, fmt.Errorf("unknown category %s/%s", category.Domain, category.Variant)
	}
	gpuArch := DetectGPUArchitecture(nodes)
	platformName := DetectPlatform(nodes)
	config := catalog.BuildConfig{
		NodesPerJob:     1,
		GpusPerNode:     catalog.GPUDefaults(gpuArch, platformName).GpusPerNode,
		GPUArchitecture: gpuArch,
		EnableMNNVL:     DefaultEnableMNNVL(gpuArch),
		IMEXMode:        d.Mode,
	}
	spec, _, err := buildResolvedWorkflowSpec(entry, category, nvcrev1alpha1.TargetSpec{}, config, platformName, gpuArch, nodes)
	if err != nil {
		return false, err
	}
	return d.RefusedFor(&spec), nil
}
