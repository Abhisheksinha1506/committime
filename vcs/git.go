package vcs

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/hashicorp/errwrap"
)

var TimeSpentNotesRef = "time-spent"

const (
	TOTAL_PREFIX = "total="
	HUMAN_PREFIX = "human="
	AI_PREFIX    = "ai="
)

var PrepCommitTmpl = template.Must(template.New("name").Parse(`#!/bin/sh
# only add time to template and message sources
# @see http://git-scm.com/docs/githooks#_prepare_commit_msg
case "$2" in
message|template) 
	# -m method
	printf "$(cat $1)$(committime -s status --commit-template)" > "$1" ;;
"")
	# interactive method
	printf "$(committime -s status --commit-template)\n$(cat $1)" > "$1" ;;	
esac
`))

var PostCommitTmpl = template.Must(template.New("name").Parse(`#!/bin/sh
#persist (punch) to newly created commit and reset the timer
committime -s status -t "{{"{{"}}.{{"}}"}}" | committime punch
committime reset
`))

var PrePushTmpl = template.Must(template.New("name").Parse(`#!/bin/sh
#push time data
committime push $1
`))

type gitTimeData struct {
	total time.Duration
	human time.Duration
	ai    time.Duration
}

func (g *gitTimeData) Total() time.Duration { return g.total }
func (g *gitTimeData) Human() time.Duration { return g.human }
func (g *gitTimeData) AI() time.Duration    { return g.ai }

// ParseTimeNote parses a refs/notes/time-spent note body.
// It supports both legacy notes ("total=<d>") and extended notes ("total=<d> human=<d> ai=<d>"),
// defaulting missing fields to 0.
func ParseTimeNote(note string) (TimeData, error) {
	data := &gitTimeData{}
	for _, token := range strings.Fields(note) {
		switch {
		case strings.HasPrefix(token, TOTAL_PREFIX):
			t, err := time.ParseDuration(token[len(TOTAL_PREFIX):])
			if err != nil {
				return data, errwrap.Wrapf(fmt.Sprintf("Failed to parse time from token '%s': {{err}}", token), err)
			}
			data.total = t
		case strings.HasPrefix(token, HUMAN_PREFIX):
			t, err := time.ParseDuration(token[len(HUMAN_PREFIX):])
			if err != nil {
				return data, errwrap.Wrapf(fmt.Sprintf("Failed to parse human time from token '%s': {{err}}", token), err)
			}
			data.human = t
		case strings.HasPrefix(token, AI_PREFIX):
			t, err := time.ParseDuration(token[len(AI_PREFIX):])
			if err != nil {
				return data, errwrap.Wrapf(fmt.Sprintf("Failed to parse ai time from token '%s': {{err}}", token), err)
			}
			data.ai = t
		}
	}
	return data, nil
}

// FormatTimeNote formats time durations for refs/notes/time-spent.
// When human and ai are both 0, it emits only "total=<d>" for legacy compatibility.
func FormatTimeNote(total, human, ai time.Duration) string {
	if human == 0 && ai == 0 {
		return fmt.Sprintf("%s%s", TOTAL_PREFIX, total)
	}
	return fmt.Sprintf("%s%s %s%s %s%s", TOTAL_PREFIX, total, HUMAN_PREFIX, human, AI_PREFIX, ai)
}

type Git struct {
	dir  string
	root string
	init string
}

func NewGit(dir string) *Git {
	return &Git{
		init: dir,
	}
}

func (g *Git) Name() string { return "git" }
func (g *Git) IsAvailable() bool {
	outbuff := bytes.NewBuffer(nil)
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Stdout = outbuff

	err := cmd.Run()
	if err != nil {
		return false
	}

	g.root = strings.TrimSpace(outbuff.String())
	g.dir = filepath.Join(g.root, ".git")
	return true
}

func (g *Git) Root() string {
	return g.root
}

func (g *Git) DefaultRemote() (string, error) {
	outbuff := bytes.NewBuffer(nil)
	cmd := exec.Command("git", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	cmd.Stdout = outbuff

	err := cmd.Run()
	if err != nil {
		return "", ErrNoRemote
	}

	//outbuff should contain full path to remote branch that is tracked for
	//the current local branch (e.g origin/remote_branch), we are only interested
	//in the first part as notes are kept in their own branch
	return strings.SplitN(outbuff.String(), "/", 2)[0], nil
}

func (g *Git) Show(commit string) (TimeData, error) {
	data := &gitTimeData{}
	args := []string{"notes", "--ref=" + TimeSpentNotesRef, "show", commit}
	outbuff := bytes.NewBuffer(nil)
	errbuff := bytes.NewBuffer(nil)
	cmd := exec.Command("git", args...)
	cmd.Stdout = outbuff
	cmd.Stderr = errbuff

	err := cmd.Run()
	if err != nil && strings.Contains(errbuff.String(), "No note found for object") {
		return data, ErrNoCommitTimeData
	}

	//in other cases present user with git output
	_, err2 := io.Copy(os.Stderr, errbuff)
	if err2 != nil {
		return data, err
	}

	if err != nil {
		return data, errwrap.Wrapf(fmt.Sprintf("Failed to show time for commit '%s' using git args %s: {{err}}", commit, args), err)
	}

	return ParseTimeNote(outbuff.String())
}

func (g *Git) Persist(t time.Duration) error {
	return g.PersistBreakdown(t, 0, 0)
}

func (g *Git) PersistBreakdown(total, human, ai time.Duration) error {
	note := FormatTimeNote(total, human, ai)
	args := []string{"notes", "--ref=" + TimeSpentNotesRef, "add", "-f", "-m", note}
	cmd := exec.Command("git", args...)
	if g.root != "" {
		cmd.Dir = g.root
	}
	err := cmd.Run()
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to persist time '%s' using git command %s: {{err}}", note, args), err)
	}

	return nil
}

func (g *Git) Pull(remote string) error {
	args := []string{"fetch", remote, fmt.Sprintf("refs/notes/%s:refs/notes/%s", TimeSpentNotesRef, TimeSpentNotesRef)}
	cmd := exec.Command("git", args...)
	buff := bytes.NewBuffer(nil)

	cmd.Stdout = os.Stdout
	cmd.Stderr = buff

	err := cmd.Run()
	if err != nil && strings.Contains(buff.String(), "Couldn't find remote ref") {
		return ErrNoRemoteTimeData
	}

	//in other cases present user with git output
	_, err2 := io.Copy(os.Stderr, buff)
	if err2 != nil {
		return err
	}

	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to fetch from remote '%s' using git command %s: {{err}}", remote, args), err)
	}

	return nil
}

func (g *Git) Push(remote string, refs string) error {

	//if time ref is already pushed, dont do it again
	if strings.Contains(refs, TimeSpentNotesRef) {
		return nil
	}

	args := []string{"push", remote, fmt.Sprintf("refs/notes/%s", TimeSpentNotesRef)}
	cmd := exec.Command("git", args...)
	buff := bytes.NewBuffer(nil)

	cmd.Stdout = os.Stdout
	cmd.Stderr = buff

	err := cmd.Run()
	if err != nil && strings.Contains(buff.String(), "src refspec refs/notes/"+TimeSpentNotesRef+" does not match any") {
		return ErrNoLocalTimeData
	}

	//in other cases present user with git output
	_, err2 := io.Copy(os.Stderr, buff)
	if err2 != nil {
		return err
	}

	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to push to remote '%s' using git command %s: {{err}}", remote, args), err)
	}

	return nil
}

func (g *Git) Hook() error {
	hpath := filepath.Join(g.dir, "hooks")

	//prepare commit msg: status()
	prepcopath := filepath.Join(hpath, "prepare-commit-msg")
	prepcof, err := os.Create(prepcopath)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to create prepare-commit-msg  '%s': {{err}}", prepcof.Name()), err)
	}

	err = os.Chmod(prepcopath, 0766)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to make prepare-commit-msg file '%s' executable: {{err}}", hpath), err)
	}

	err = PrepCommitTmpl.Execute(prepcof, struct{}{})
	if err != nil {
		return errwrap.Wrapf("Failed to run post-commit template: {{err}}", err)
	}

	//post commit: lap()
	postcopath := filepath.Join(hpath, "post-commit")
	postcof, err := os.Create(postcopath)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to create post-commit '%s': {{err}}", postcof.Name()), err)
	}

	err = os.Chmod(postcopath, 0766)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to make post-commit file '%s' executable: {{err}}", hpath), err)
	}

	err = PostCommitTmpl.Execute(postcof, struct{}{})
	if err != nil {
		return errwrap.Wrapf("Failed to run post-commit template: {{err}}", err)
	}

	//post receive: push()
	prepushpath := filepath.Join(hpath, "pre-push")
	prepushf, err := os.Create(prepushpath)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to create pre-push  '%s': {{err}}", prepushf.Name()), err)
	}

	err = os.Chmod(prepushpath, 0766)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to make pre-push file '%s' executable: {{err}}", hpath), err)
	}

	err = PrePushTmpl.Execute(prepushf, struct{}{})
	if err != nil {
		return errwrap.Wrapf("Failed to run pre-push template: {{err}}", err)
	}

	return nil
}
