package main

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

var releaseVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

func isReleaseVersion(version string) bool {
	return releaseVersionPattern.MatchString(version)
}

func matchVoiceToTextReleaseAsset(request updater.CheckRequest, assets []github.ReleaseAsset) int {
	if request.Platform != "windows" || request.Arch != "amd64" {
		return -1
	}
	for index, asset := range assets {
		if strings.EqualFold(asset.Name, "voice-to-text.exe") {
			return index
		}
	}
	return -1
}

type configurableGitHubProvider struct {
	mu            sync.RWMutex
	repository    string
	checksumAsset string
	prerelease    bool
	delegate      updater.Provider
}

func newConfigurableGitHubProvider(repository, checksumAsset string) *configurableGitHubProvider {
	return &configurableGitHubProvider{
		repository:    repository,
		checksumAsset: checksumAsset,
	}
}

func (p *configurableGitHubProvider) SetPrerelease(enabled bool) {
	p.mu.Lock()
	p.prerelease = enabled
	p.mu.Unlock()
}

func (p *configurableGitHubProvider) Name() string {
	return "GitHub Releases"
}

func (p *configurableGitHubProvider) Check(ctx context.Context, request updater.CheckRequest) (*updater.Release, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	provider, err := github.New(github.Config{
		Repository:    p.repository,
		Prerelease:    p.prerelease,
		ChecksumAsset: p.checksumAsset,
		AssetMatcher:  matchVoiceToTextReleaseAsset,
	})
	if err != nil {
		return nil, err
	}
	p.delegate = provider
	return provider.Check(ctx, request)
}

func (p *configurableGitHubProvider) Download(ctx context.Context, release *updater.Release, destination io.Writer, onProgress func(int64, int64)) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.delegate == nil {
		return errors.New("GitHub release provider has not checked for an update")
	}
	return p.delegate.Download(ctx, release, destination, onProgress)
}
