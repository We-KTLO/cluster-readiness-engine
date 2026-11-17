// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package certification

import (
	"os"

	nvcrev1alpha1 "github.com/NVIDIA/cluster-readiness-engine/api/v1alpha1"
	"github.com/NVIDIA/cluster-readiness-engine/pkg/controller"
)

// renderCertification is renderCertificationTo with its per-category notes on
// os.Stderr and without host-managed IMEX, the shape the render tests call.
// Both CLI paths call renderCertificationTo, through
// renderResolvedDetectingOCINetwork, so that the IMEX mode the dry-run detects
// reaches the build.
//
// unparam is silenced because every render test passes the offline values:
// gkeTCPXONetworks nil, tcpxoPluginVersion "", ociSecondaryNetwork
// catalog.DefaultOCISecondaryNetwork and fabric nil. The parameters are kept
// so the existing call sites stay as they are.
//
//nolint:unparam
func renderCertification(
	cert *nvcrev1alpha1.Certification, platformName, gpuArchOverride string, gkeTCPXONetworks []string,
	tcpxoPluginVersion, ociSecondaryNetwork string, fabric *controller.FabricResolution,
) ([]nvcrev1alpha1.Workflow, error) {
	return renderCertificationTo(os.Stderr, cert, platformName, gpuArchOverride, gkeTCPXONetworks,
		tcpxoPluginVersion, ociSecondaryNetwork, fabric, "")
}
