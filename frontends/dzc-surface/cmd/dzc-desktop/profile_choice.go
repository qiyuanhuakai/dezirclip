package main

import (
	"bytes"
	"context"
	"github.com/MoeForge/moego/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
)

func openProfile(ctx context.Context, version string, start bool) (*client.Client, bool, error) {
	actions, err := client.OpenDesktop(ctx, version, start)
	var choice *client.ProfileChoices
	if start && errors.As(err, &choice) {
		selected, askErr := askProfile(ctx, choice)
		if askErr != nil {
			return nil, false, askErr
		}
		if selected < 0 {
			return nil, true, nil
		}
		install, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		if err = choice.Choose(install, selected); err == nil {
			actions, err = client.OpenDesktop(ctx, version, true)
		}
	}
	if err != nil && start {
		var reason string
		for _, code := range []string{"ProfileKeyUnavailable", "ProfileInUse", "ProfileEndpointUnavailable", "ProfileUpgradeNeedsSpace", "ProfileChoiceRequired"} {
			if strings.Contains(err.Error(), code) {
				reason = code
				break
			}
		}
		if reason != "" {
			showProfileError(reason)
		}
	}
	return actions, false, err
}

func profileRunDialog(callback func(nativeLanguage) error) error {
	mygo.App.SetName("DezirClip")
	mygo.App.OnWindowAllClosed(func() {})
	done := make(chan error, 1)
	mygo.App.WhenReady(func() {
		initializeSystemLanguage()
		go func() { done <- callback(mainLanguage("system")); mygo.App.Quit() }()
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	default:
		return context.Canceled
	}
}

func showProfileError(code string) {
	_ = profileRunDialog(func(language nativeLanguage) error {
		msg := map[string][2]string{
			"ProfileKeyUnavailable":      {"Unlock this account’s key store and reopen DezirClip. Your original data is unchanged.", "请解锁原账户的密钥存储，再打开 DezirClip。原记录未更改。"},
			"ProfileEndpointUnavailable": {"Check your account’s access to the data and runtime directories. Reopen DezirClip to retry.", "请检查当前账户对数据目录和运行时目录的访问权限，再打开 DezirClip 重试。"},
			"ProfileInUse":               {"Quit both editions, including the tray and background service, then reopen DezirClip.", "请先退出两个版本的托盘及后台服务，再打开 DezirClip。"},
			"ProfileUpgradeNeedsSpace":   {"Free enough space for a copy of the database and attachments, then reopen DezirClip.", "请为数据库和附件的备份腾出磁盘空间，再打开 DezirClip。"},
			"ProfileChoiceRequired":      {"Reopen DezirClip to choose the history directory.", "请重新打开 DezirClip 选择记录目录。"},
		}[code]
		label := msg[0]
		if language != "en" {
			label = msg[1]
		}
		_, err := mygo.Dialog.Message(mygo.MessageOptions{Title: "DezirClip", Message: label, Type: mygo.MessageWarning})
		return err
	})
}

// Keep the one-shot dialog event loop separate from the resident's event
// loop. The child only returns an index and never opens a profile itself.
func askProfile(ctx context.Context, choice *client.ProfileChoices) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return -1, err
	}
	data, err := json.Marshal(choice)
	if err != nil {
		return -1, err
	}
	cmd := exec.CommandContext(ctx, exe, "--profile-choice")
	cmd.Stdin = bytes.NewReader(data)
	result, err := cmd.Output()
	if err != nil {
		return -1, err
	}
	switch strings.TrimSpace(string(result)) {
	case "first":
		return 0, nil
	case "second":
		return 1, nil
	default:
		return -1, nil
	}
}

func profileMessage(candidates []client.ProfileCandidate, l nativeLanguage) mygo.MessageOptions {
	question, pattern, missing := "Which history should DezirClip open? Both directories will be kept.", "%d records", "Unavailable"
	buttons := []string{"Use 1", "Use 2", "Cancel"}
	switch l {
	case "zh":
		question, pattern, missing = "请选择要使用的历史记录。两个目录都会保留。", "%d 条记录", "暂时无法读取"
		buttons = []string{"使用 1", "使用 2", "取消"}
	case "tw":
		question, pattern, missing = "請選擇要使用的歷史記錄。兩個目錄都會保留。", "%d 筆記錄", "暫時無法讀取"
		buttons = []string{"使用 1", "使用 2", "取消"}
	}
	var detail []string
	for i, c := range candidates {
		count := missing
		if c.Summary != nil {
			count = fmt.Sprintf(pattern, c.Summary.Records)
		}
		detail = append(detail, fmt.Sprintf("%d. %s\n%s", i+1, count, profileDisplayPath(c.Directory)))
	}
	return mygo.MessageOptions{Title: "DezirClip", Message: question, Detail: strings.Join(detail, "\n\n"), Buttons: buttons, Type: mygo.MessageQuestion, DefaultButton: 2, CancelButton: 2}
}

func showProfileChoice() error {
	var choice client.ProfileChoices
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 128*1024)).Decode(&choice); err != nil || len(choice.Candidates) != 2 {
		return client.ErrProtocol
	}
	return profileRunDialog(func(l nativeLanguage) error {
		result, err := mygo.Dialog.Message(profileMessage(choice.Candidates, l))
		if err == nil && result.Button >= 0 && result.Button < 2 && choice.Candidates[result.Button].Summary != nil {
			_, err = fmt.Fprintln(os.Stdout, []string{"first", "second"}[result.Button])
		}
		return err
	})
}
