package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
)

const nativeUpdateStartupDelay = 15 * time.Second

func checkResidentUpdate(ctx context.Context, database, channel string, automatic bool) (*nativeUpdateCheck, error) {
	due, err := recordNativeUpdateAttempt(database, channel, automatic, time.Now())
	if automatic {
		if err != nil {
			return nil, errUpdateSchedule
		}
		if !due {
			return nil, nil
		}
	}
	raw, err := checkDesktopUpdate(ctx, channel)
	if err != nil {
		return nil, err
	}
	result, err := parseNativeUpdate(raw, channel)
	if err != nil {
		return nil, err
	}
	_, support := mygoUpdateTarget()
	if result.Available != nil && (support == updateDeb || support == updateRPM) {
		artifact, err := packageUpdateArtifact(ctx, result.Available.Version, support)
		if err != nil {
			return nil, err
		}
		result.Available.Artifact = artifact
	}
	return &nativeUpdateCheck{Result: result, Checked: time.Now()}, nil
}

func packageUpdateArtifact(ctx context.Context, version, support string) (*mygoArtifact, error) {
	filename := mygoUpdateFilename(version, support)
	if filename == "" {
		return nil, errors.New("update_unsupported_platform")
	}
	endpoint := desktopReleasesURL + "/download/v" + version + "/" + url.PathEscape(filename)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+".sig", nil)
	if err != nil {
		return nil, errUpdateVerification
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: updateRedirect}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("update_check_failed")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("update_server_failed")
	}
	const maximum = 4096
	raw, err := io.ReadAll(io.LimitReader(response.Body, maximum+1))
	if err != nil || len(raw) > maximum || strings.TrimSpace(string(raw)) == "" {
		return nil, errUpdateVerification
	}
	return &mygoArtifact{URL: endpoint, Signature: string(raw)}, nil
}

// A failed check is part of the channel's state until another check replaces it.
func failedResidentUpdateCheck(channel, version string, err error, checked time.Time) *nativeUpdateCheck {
	return &nativeUpdateCheck{
		Result:  nativeUpdateResult{Channel: channel, CurrentVersion: version},
		Checked: checked, Failure: err.Error(),
	}
}

func residentUpdateArtifact(check *nativeUpdateCheck, channel, version string, expected *mygoArtifact) (mygoArtifact, error) {
	if !check.ValidFor(channel, buildinfo.Version, time.Now()) || check.Result.Status != "available" ||
		check.Result.Available == nil || check.Result.Available.Version != version ||
		check.Result.Available.Artifact == nil || expected == nil || *expected != *check.Result.Available.Artifact {
		return mygoArtifact{}, errors.New("update_invalid_manifest")
	}
	return *check.Result.Available.Artifact, nil
}

func downloadResidentUpdate(ctx context.Context, artifact mygoArtifact, version, target, support string, progress func(nativeInstallProgress)) (mygoInstallRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	path, err := downloadMyGoUpdate(ctx, artifact, version, target, support, func(downloaded, total int64) {
		progress(nativeInstallProgress{Phase: updateDownloading, Downloaded: downloaded, Total: total})
	})
	if err != nil {
		return mygoInstallRequest{}, err
	}
	request := mygoInstallRequest{Path: path, Version: version, Signature: artifact.Signature, Support: support}
	if err := request.validate(); err != nil {
		discardResidentUpdate(path)
		return mygoInstallRequest{}, err
	}
	if err := preflightMyGoUpdate(ctx, &request); err != nil {
		discardResidentUpdate(path)
		return mygoInstallRequest{}, err
	}
	return request, nil
}

func discardResidentUpdate(path string) {
	_ = os.Remove(path)
	_ = os.Remove(filepath.Dir(path))
}
