package software

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// release is the part of GitHub's latest release we read: its tag, its page and its files.
type release struct {
	Tag   string `json:"tag_name"`
	Page  string `json:"html_url"`
	Files []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (r *release) fileURL(name string) string {
	for _, f := range r.Files {
		if f.Name == name {
			return f.URL
		}
	}
	return ""
}

// robotFiles are the files a release needs for the robot, in the order they are fetched. A release without them
// (a phone-only fix, say) has nothing the robot can install, so it isn't offered.
func robotFiles(version string) []string {
	return []string{"SHA256SUMS", "SHA256SUMS.sig", "H_BetterBotRobot-" + version + "-linux-" + runtime.GOARCH, robotPage(version)}
}

// forRobot says whether the release has every file the robot needs.
func (r *release) forRobot() bool {
	for _, name := range robotFiles(strings.TrimPrefix(r.Tag, "v")) {
		if r.fileURL(name) == "" {
			return false
		}
	}
	return true
}

// newestRelease asks GitHub for our latest release, for a minute at most.
func (u *Installer) newestRelease(ctx context.Context) (*release, error) {
	if u.github == "" {
		return nil, errors.New("this build has no release repository")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.apiBase+"/repos/"+u.github+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	answer, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s for the latest release", answer.Status)
	}
	found := &release{}
	if err := json.NewDecoder(answer.Body).Decode(found); err != nil {
		return nil, err
	}
	return found, nil
}

// Check asks GitHub for the latest release. It leaves State and Error alone: a check during an install keeps
// "applying", and a check that fails keeps the last answer and sets only CheckError.
func (u *Installer) Check(ctx context.Context) (Report, error) {
	u.mu.Lock()
	u.lastTry = time.Now()
	u.mu.Unlock()
	rel, err := u.newestRelease(ctx)
	if err != nil {
		u.log.Info("no answer about releases", "err", err)
		u.edit(func(s *Report) { s.CheckError = noAnswer })
		return u.Report(), err
	}
	u.edit(func(s *Report) {
		s.CheckError = ""
		s.CheckedAt = time.Now()
		s.LatestVersion = rel.Tag
		s.ReleaseURL = rel.Page
		s.UpdateAvailable = rel.forRobot() && Newer(rel.Tag, s.CurrentVersion)
	})
	return u.Report(), nil
}

// CheckSoon is the apps' check: one made in the last few minutes answers for it.
func (u *Installer) CheckSoon(ctx context.Context) Report {
	u.mu.Lock()
	recent := time.Since(u.lastTry) < checkReuse
	u.mu.Unlock()
	if !recent {
		_, _ = u.Check(ctx)
	}
	return u.Report()
}

// RunChecks looks for a new release a little after the start and then daily, so GET /api/software (which the apps
// read from away too) always says what waits. Nothing runs without a repository.
func (u *Installer) RunChecks(stop <-chan struct{}) {
	if u.github == "" {
		return
	}
	for wait := firstCheckAfter; ; wait = checkEvery {
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
		_, _ = u.Check(context.Background())
	}
}

// apply fetches the latest release's robot files and installs them.
func (u *Installer) apply(ctx context.Context) error {
	rel, err := u.newestRelease(ctx)
	if err != nil {
		u.log.Info("update: no release", "err", err)
		return u.giveUp(Refused(noAnswer))
	}
	if !Newer(rel.Tag, u.Report().CurrentVersion) {
		return u.giveUp(Refused(fmt.Sprintf("This robot already runs %s or newer.", rel.Tag)))
	}
	var up Upload
	into := []*[]byte{&up.Sums, &up.Sig, &up.Bin, &up.Web}
	for i, name := range robotFiles(strings.TrimPrefix(rel.Tag, "v")) {
		url := rel.fileURL(name)
		if url == "" {
			return u.giveUp(Refused(fmt.Sprintf("The release %s has no %s, so there is nothing to install.", rel.Tag, name)))
		}
		if *into[i], err = u.fetch(ctx, url); err != nil {
			u.log.Info("update: download failed", "file", name, "err", err)
			return u.giveUp(Refused("The robot couldn't download the update. Check its internet and try again."))
		}
	}
	return u.installSigned(up)
}

// fetch downloads one file of a release.
func (u *Installer) fetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	answer, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, answer.Status)
	}
	return io.ReadAll(answer.Body)
}
