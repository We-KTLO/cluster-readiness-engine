// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package certification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/testutil/imex"
)

// hostIMEXReader stands in for the dry-run client. It serves no ResourceSlices,
// so AWS GB300 fabric detection renders its default RoCE fabric, and no
// NetworkAttachmentDefinitions.
type hostIMEXReader struct{}

func (hostIMEXReader) List(_ context.Context, list client.ObjectList, _ ...client.ListOption) error {
	switch list.(type) {
	case *resourcev1.ResourceSliceList, *unstructured.UnstructuredList:
		return nil
	}
	return fmt.Errorf("unexpected list %T", list)
}

func (hostIMEXReader) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return errors.New("unexpected Get")
}

// TestCertificationRenderHostIMEX covers host-managed IMEX through the CLI.
// A dry-run case renders against the nodes it lists, as runCertificationRender
// does after discovery: when every node carries
// nvcre.nvidia.com/imex-mode=host, the GB200/GB300 categories render no
// ComputeDomain and no compute-domain claim and carry the CDI annotation and
// the nvidia runtime class instead, single-node categories included, and on
// AWS GB300 the RoCE claim stays. One unlabelled node keeps the ComputeDomain
// path and prints the note the controllers emit as an IMEXModeDetection
// event. Offline render has no nodes and keeps the ComputeDomain path. Each
// case records only what the mode changes.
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
			fabric, fabricErr := resolveDryRunFabric(ctx, hostIMEXReader{}, cert, cfg.Nodes, "", &stderr)
			if fabricErr != nil {
				return fabricErr
			}
			workflows, err = renderDryRun(ctx, cert, cfg.Nodes, "", "", nil, "", fabric, hostIMEXReader{}, "default", &stderr)
		} else {
			workflows, err = renderOffline(cert, "", "", &stderr)
		}
		if err != nil {
			return err
		}

		type workflow struct {
			Workflow     string            `json:"workflow"`
			Dependencies []imex.Dependency `json:"dependencies"`
		}
		out := struct {
			Workflows []workflow `json:"workflows"`
			Stderr    string     `json:"stderr,omitempty"`
		}{Workflows: make([]workflow, 0, len(workflows)), Stderr: stderr.String()}
		for i := range workflows {
			deps, projectErr := imex.Project(workflows[i].Spec.Dependencies)
			if projectErr != nil {
				return projectErr
			}
			out.Workflows = append(out.Workflows, workflow{Workflow: workflows[i].Name, Dependencies: deps})
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		tc.Actual = string(data) + "\n"
		return nil
	})
}
