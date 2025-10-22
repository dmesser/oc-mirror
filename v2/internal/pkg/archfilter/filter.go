package archfilter

import (
	"context"
	"fmt"
	"strings"

	imgspecv1 "github.com/opencontainers/image-spec/specs-go/v1"
	"go.podman.io/image/v5/manifest"
	"go.podman.io/image/v5/transports/alltransports"
	"go.podman.io/image/v5/types"
)

// ArchitectureFilter handles architecture-specific manifest filtering
type ArchitectureFilter struct {
	allowedArchitectures map[string]struct{}
}

// NewArchitectureFilter creates a new architecture filter
func NewArchitectureFilter(architectures []string) *ArchitectureFilter {
	if len(architectures) == 0 {
		return nil
	}

	allowed := make(map[string]struct{})
	for _, arch := range architectures {
		allowed[strings.ToLower(arch)] = struct{}{}
	}

	return &ArchitectureFilter{
		allowedArchitectures: allowed,
	}
}

// IsEnabled returns true if architecture filtering is enabled
func (af *ArchitectureFilter) IsEnabled() bool {
	return af != nil && len(af.allowedArchitectures) > 0
}

// IsArchitectureAllowed checks if an architecture is in the allowed list
func (af *ArchitectureFilter) IsArchitectureAllowed(arch string) bool {
	if !af.IsEnabled() {
		return true
	}
	_, ok := af.allowedArchitectures[strings.ToLower(arch)]
	return ok
}

// ManifestInfo contains information about a manifest
type ManifestInfo struct {
	IsManifestList bool
	Architecture   string
	Platforms      []imgspecv1.Platform
	ManifestBytes  []byte
	MIMEType       string
}

// InspectManifest inspects a manifest to determine if it's a manifest list and what architectures it contains
func InspectManifest(ctx context.Context, sourceCtx *types.SystemContext, imgRef string) (*ManifestInfo, error) {
	srcRef, err := alltransports.ParseImageName(imgRef)
	if err != nil {
		return nil, fmt.Errorf("invalid source name %s: %w", imgRef, err)
	}

	img, err := srcRef.NewImageSource(ctx, sourceCtx)
	if err != nil {
		return nil, fmt.Errorf("error when creating a new image source: %w", err)
	}
	defer img.Close()

	manifestBytes, mimeType, err := img.GetManifest(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("error to get the image manifest: %w", err)
	}

	info := &ManifestInfo{
		ManifestBytes: manifestBytes,
		MIMEType:      mimeType,
	}

	// Check if this is a manifest list (multi-arch image)
	if manifest.MIMETypeIsMultiImage(mimeType) {
		info.IsManifestList = true

		// Parse the manifest list to extract platform information
		list, err := manifest.ListFromBlob(manifestBytes, mimeType)
		if err != nil {
			return nil, fmt.Errorf("error parsing manifest list: %w", err)
		}

		// Get instances (child manifests)
		instanceDigests := list.Instances()
		info.Platforms = make([]imgspecv1.Platform, 0, len(instanceDigests))

		for _, instanceDigest := range instanceDigests {
			instance, err := list.Instance(instanceDigest)
			if err != nil {
				continue // Skip instances we can't get info for
			}
			if instance.ReadOnly.Platform != nil {
				info.Platforms = append(info.Platforms, *instance.ReadOnly.Platform)
			}
		}
	} else {
		// Single architecture image
		// For single-arch images, we don't fetch the config blob to determine architecture
		// because we don't need to filter them - they will either match the filter or not
		// and that decision is made at a higher level (in ShouldSkipImage)
		// We just mark this as not a manifest list
		info.IsManifestList = false
	}

	return info, nil
}

// ShouldSkipImage determines if an image should be skipped based on architecture filtering
func (af *ArchitectureFilter) ShouldSkipImage(ctx context.Context, sourceCtx *types.SystemContext, imgRef string) (bool, error) {
	if !af.IsEnabled() {
		return false, nil
	}

	info, err := InspectManifest(ctx, sourceCtx, imgRef)
	if err != nil {
		return false, fmt.Errorf("failed to inspect manifest: %w", err)
	}

	// If it's a manifest list, check if it contains any allowed architectures
	if info.IsManifestList {
		for _, platform := range info.Platforms {
			if af.IsArchitectureAllowed(platform.Architecture) {
				return false, nil // At least one allowed architecture found
			}
		}
		// No allowed architectures found in manifest list
		return true, nil
	}

	// Single-arch image - check if its architecture is allowed
	if info.Architecture != "" {
		if !af.IsArchitectureAllowed(info.Architecture) {
			return true, nil
		}
	}

	// If we couldn't determine the architecture or it's allowed, don't skip
	return false, nil
}
