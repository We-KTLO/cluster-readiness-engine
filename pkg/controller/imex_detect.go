// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/platform"
)

// kindComputeDomain is the kind of the DRA driver's ComputeDomain.
const kindComputeDomain = "ComputeDomain"

// IMEXDetection is host-managed IMEX detection over a target's nodes.
type IMEXDetection struct {
	// Mode is platform.IMEXModeHost when every considered node carries
	// nvcre.nvidia.com/imex-mode=host, and "" otherwise.
	Mode string
	// Considered is how many nodes the detection read: the target nodes of
	// its majority GPU architecture, the set the Workflow partitions.
	Considered int
	// Labelled is how many considered nodes carry the label with the value host.
	Labelled int
	// NotHost names the considered nodes without it, a node that carries the
	// label with another value as "name (label=value)".
	NotHost []string
	// gpuArch is the considered nodes' GPU architecture.
	gpuArch string
	// otherValue is true when a considered node carries the label with a
	// value other than host.
	otherValue bool
}

// Refused reports a GB200/GB300 target where the operator asked for
// host-managed IMEX on some nodes and NVCRE did not use it: some but not all
// considered nodes are labelled host, or a node carries the label with
// another value. Detection never guesses, so the ComputeDomain path is
// rendered. Other architectures render no ComputeDomain, so there is nothing
// to refuse there. Whether a given Workflow renders one is RefusedFor.
func (d IMEXDetection) Refused() bool {
	return d.Mode == "" && (d.Labelled > 0 || d.otherValue) && (d.gpuArch == gpuArchGB200 || d.gpuArch == gpuArchGB300)
}

// RefusedFor is Refused for a Workflow that renders a ComputeDomain, the only
// case in which the IMEXModeDetection message is true: a category whose entry
// renders none (DCGM, GEMM) gets no event even on a refused target. The
// controllers emit the event and the CLI dry-run renders print the message
// exactly when it holds (ADR-075's rule for detection: say why when refusing).
func (d IMEXDetection) RefusedFor(spec *nvcrev1alpha1.WorkflowSpec) bool {
	return d.Refused() && RendersComputeDomain(spec)
}

// RendersComputeDomain reports whether spec creates a ComputeDomain: as a
// dependency, or in an override's dependencies still to be applied.
func RendersComputeDomain(spec *nvcrev1alpha1.WorkflowSpec) bool {
	for i := range spec.Dependencies {
		if extractKind(spec.Dependencies[i].Raw) == kindComputeDomain {
			return true
		}
	}
	for i := range spec.Overrides {
		for j := range spec.Overrides[i].Dependencies {
			if extractKind(spec.Overrides[i].Dependencies[j].Raw) == kindComputeDomain {
				return true
			}
		}
	}
	return false
}

// Message is the IMEXModeDetection event text, which the CLI dry-run renders
// print to stderr as well.
func (d IMEXDetection) Message() string {
	return fmt.Sprintf("Host-managed IMEX is not used: %d of %d target nodes carry %s=%s; not: %s."+
		" Every target node must carry it, so the ComputeDomain path is rendered.",
		d.Labelled, d.Considered, platform.IMEXModeLabel, platform.IMEXModeHost, joinLimited(d.NotHost))
}

// DetectIMEX detects host-managed IMEX on the target nodes the Workflow runs
// on: the nodes of the majority GPU architecture (detectGPUArchConsistent,
// every node when none carries an architecture label), before nodes with too
// few GPUs are dropped. Both controllers and both CLI dry-run renders call it,
// so the preview and the run decide over the same node set.
func DetectIMEX(nodes []corev1.Node) IMEXDetection {
	gpuArch, considered := detectGPUArchConsistent(nodes)
	d := IMEXDetection{Mode: platform.DetectIMEXMode(considered), Considered: len(considered), gpuArch: gpuArch}
	for i := range considered {
		value, ok := considered[i].Labels[platform.IMEXModeLabel]
		switch {
		case ok && value == platform.IMEXModeHost:
			d.Labelled++
		case ok:
			d.otherValue = true
			d.NotHost = append(d.NotHost,
				fmt.Sprintf("%s (%s=%s)", considered[i].Name, platform.IMEXModeLabel, value))
		default:
			d.NotHost = append(d.NotHost, considered[i].Name)
		}
	}
	return d
}
