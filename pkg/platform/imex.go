// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package platform

import corev1 "k8s.io/api/core/v1"

// IMEXModeLabel marks a node whose IMEX daemon the host runs (the nvidia-imex
// service) rather than the DRA driver's ComputeDomain daemons. Value:
// IMEXModeHost. On such nodes the GB200/GB300 templates take the IMEX channels
// from the node's CDI spec instead of creating a ComputeDomain.
const IMEXModeLabel = "nvcre.nvidia.com/imex-mode"

// IMEXModeHost is the IMEXModeLabel value for host-managed IMEX.
const IMEXModeHost = "host"

// DetectIMEXMode returns IMEXModeHost when there is at least one node and every
// node carries IMEXModeLabel=host, and "" otherwise. It never guesses: an empty,
// mixed or unlabelled set keeps the ComputeDomain path.
func DetectIMEXMode(nodes []corev1.Node) string {
	if len(nodes) == 0 {
		return ""
	}
	for i := range nodes {
		if nodes[i].Labels[IMEXModeLabel] != IMEXModeHost {
			return ""
		}
	}
	return IMEXModeHost
}
