package mirror

import (
	"context"
	"fmt"

	"go.podman.io/image/v5/copy"
	"go.podman.io/image/v5/manifest"
	"go.podman.io/image/v5/signature"
	"go.podman.io/image/v5/transports/alltransports"
	"go.podman.io/image/v5/types"

	"github.com/openshift/oc-mirror/v2/internal/pkg/archfilter"
)

// CopySparseManifestList copies a multi-arch image with only specified architectures,
// preserving the original manifest list digest by copying the manifest list as-is
// but only copying child manifests and blobs for the specified architectures.
//
// This requires a destination registry configured to skip manifest validation
// (e.g., distribution with validation.manifests.urls.allow disabled).
func CopySparseManifestList(
	ctx context.Context,
	policyContext *signature.PolicyContext,
	sourceCtx *types.SystemContext,
	destCtx *types.SystemContext,
	src string,
	dest string,
	archFilter *archfilter.ArchitectureFilter,
) error {
	if archFilter == nil || !archFilter.IsEnabled() {
		return fmt.Errorf("architecture filter is required for sparse manifest list copying")
	}

	// Parse source and destination
	srcRef, err := alltransports.ParseImageName(src)
	if err != nil {
		return fmt.Errorf("invalid source name %s: %w", src, err)
	}

	destRef, err := alltransports.ParseImageName(dest)
	if err != nil {
		return fmt.Errorf("invalid destination name %s: %w", dest, err)
	}

	// Sparse manifest lists only work with Docker registries
	// OCI layouts and other transports don't support digest-only references in the same way
	if srcRef.DockerReference() == nil || destRef.DockerReference() == nil {
		return fmt.Errorf("sparse manifest list copying is only supported for docker:// transports, got source=%s dest=%s",
			srcRef.Transport().Name(), destRef.Transport().Name())
	}

	// First, inspect the manifest to get architecture information
	info, err := archfilter.InspectManifest(ctx, sourceCtx, src)
	if err != nil {
		return fmt.Errorf("failed to inspect manifest: %w", err)
	}

	if !info.IsManifestList {
		return fmt.Errorf("image is not a manifest list")
	}

	// Parse the manifest list to get child manifest digests
	manifestList, err := manifest.ListFromBlob(info.ManifestBytes, info.MIMEType)
	if err != nil {
		return fmt.Errorf("error parsing manifest list: %w", err)
	}

	// Get all instance digests
	instanceDigests := manifestList.Instances()

	// Copy each child manifest that matches our architecture filter
	copiedCount := 0
	for _, instanceDigest := range instanceDigests {
		// Get instance info including platform
		instance, err := manifestList.Instance(instanceDigest)
		if err != nil {
			return fmt.Errorf("error getting instance info for %s: %w", instanceDigest, err)
		}

		// Check if this architecture should be copied
		if instance.ReadOnly.Platform != nil {
			arch := instance.ReadOnly.Platform.Architecture
			if !archFilter.IsArchitectureAllowed(arch) {
				// Skip this architecture
				continue
			}

			// Copy this specific architecture using copy.Image
			// We need to use digest-only references to avoid the "tag and digest" error

			// Build Docker references with digest (we already validated both are Docker refs)
			srcWithDigest := fmt.Sprintf("%s://%s@%s",
				srcRef.Transport().Name(),
				srcRef.DockerReference().Name(),
				instanceDigest.String())

			srcRefWithDigest, err := alltransports.ParseImageName(srcWithDigest)
			if err != nil {
				return fmt.Errorf("invalid source reference for digest %s: %w", instanceDigest, err)
			}

			destWithDigest := fmt.Sprintf("%s://%s@%s",
				destRef.Transport().Name(),
				destRef.DockerReference().Name(),
				instanceDigest.String())

			destRefWithDigest, err := alltransports.ParseImageName(destWithDigest)
			if err != nil {
				return fmt.Errorf("invalid destination reference for digest %s: %w", instanceDigest, err)
			}

			// Copy this specific architecture
			_, err = copy.Image(ctx, policyContext, destRefWithDigest, srcRefWithDigest, &copy.Options{
				SourceCtx:      sourceCtx,
				DestinationCtx: destCtx,
				ReportWriter:   nil,
			})
			if err != nil {
				return fmt.Errorf("error copying architecture %s: %w", arch, err)
			}

			copiedCount++
		}
	}

	if copiedCount == 0 {
		return fmt.Errorf("no architectures matched the filter: %v", archFilter)
	}

	// Now copy the manifest list itself to preserve the original digest
	// This will reference all child manifests (including ones we didn't copy)
	// creating a sparse manifest list
	_, err = copy.Image(ctx, policyContext, destRef, srcRef, &copy.Options{
		SourceCtx:          sourceCtx,
		DestinationCtx:     destCtx,
		ImageListSelection: copy.CopySpecificImages,
		ReportWriter:       nil,
		// Important: We want to copy the manifest list as-is
		// This preserves the original digest even though we only copied some child manifests
	})
	if err != nil {
		return fmt.Errorf("error copying manifest list: %w", err)
	}

	return nil
}
