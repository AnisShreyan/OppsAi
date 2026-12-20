//go:build linux

package projects

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/sys/unix"
)

const (
	gitExecutable = "/usr/bin/git"
	prlimit       = "/usr/bin/prlimit"
	maxTreeBytes  = 64 << 20
	maxTreeFiles  = 4096
	maxTreeFile   = 16 << 20
)

var cloneSlot = make(chan struct{}, 1)

func (h Handler) canClone() bool {
	if !filepath.IsAbs(h.PrivateDir) {
		return false
	}
	for _, program := range []string{gitExecutable, prlimit} {
		info, err := os.Stat(program)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return false
		}
	}
	info, err := os.Lstat(h.PrivateDir)
	return err == nil && info.IsDir() && info.Mode().Perm()&0077 == 0 && ownedByDashboard(info)
}

func ownedByDashboard(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}

func (h Handler) clone(requestContext context.Context, name, target, rawURL string) (Project, error) {
	repository, err := repositoryURL(rawURL)
	if err != nil {
		return Project{}, err
	}
	if !h.canClone() {
		return Project{}, errCloneUnavailable
	}
	select {
	case cloneSlot <- struct{}{}:
		defer func() { <-cloneSlot }()
	default:
		return Project{}, errCloneBusy
	}

	ctx, cancel := context.WithTimeout(requestContext, 90*time.Second)
	defer cancel()
	workspace, err := os.OpenRoot(h.Workspace)
	if err != nil {
		return Project{}, err
	}
	defer workspace.Close()
	if _, err := workspace.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = pathConflict
		}
		return Project{}, err
	}
	scratch, err := os.MkdirTemp(h.PrivateDir, ".git-import-")
	if err != nil {
		return Project{}, err
	}
	defer os.RemoveAll(scratch)
	importToken := rand.Text()
	proxy, proxyServer, err := startCloneProxy(ctx, repository.Host, importToken)
	if err != nil {
		return Project{}, err
	}
	defer proxyServer.Close()

	gitDirectory := filepath.Join(scratch, "repository")
	env := gitEnvironment(scratch, "http://oppsai:"+importToken+"@"+proxy.Addr().String())
	if err := gitCommand(ctx, scratch, env, "--config-env=http.proxy=OPPSAI_GIT_PROXY", "clone", "--quiet", "--depth=1", "--single-branch", "--no-tags",
		"--no-checkout", "--no-recurse-submodules", "--template=", "--", repository.String(), gitDirectory).Run(); err != nil {
		return Project{}, errCloneFailed
	}
	env = gitEnvironment(scratch, "")
	if err := gitCommand(ctx, gitDirectory, env, "read-tree", "HEAD").Run(); err != nil {
		return Project{}, errCloneFailed
	}

	private, err := workspaceStageRoot(workspace)
	if err != nil {
		return Project{}, err
	}
	defer private.Close()
	stage := rand.Text()
	if err := private.Mkdir(stage, 0700); err != nil {
		return Project{}, err
	}
	defer private.RemoveAll(stage)
	stageRoot, err := private.OpenRoot(stage)
	if err != nil {
		return Project{}, err
	}
	defer stageRoot.Close()
	if err := archiveWorktree(ctx, cancel, gitDirectory, env, stageRoot); err != nil {
		return Project{}, err
	}
	if err := copyGitMetadata(ctx, stageRoot, filepath.Join(gitDirectory, ".git")); err != nil {
		return Project{}, err
	}
	runtime := detectRuntime(stageRoot)
	return h.publishProject(ctx, name, target, runtime, workspace, private, stage, stageRoot)
}

func gitEnvironment(home, proxy string) []string {
	env := []string{
		"PATH=/usr/bin:/bin", "HOME=" + home, "XDG_CONFIG_HOME=" + home, "LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/usr/bin/false", "GIT_PROTOCOL_FROM_USER=0",
	}
	settings := [][2]string{
		{"core.hooksPath", "/dev/null"},
		{"credential.helper", ""},
		{"http.sslVerify", "true"},
		{"http.followRedirects", "false"},
		{"http.proxyAuthMethod", "basic"},
		{"http.maxRequests", "1"},
		{"http.lowSpeedLimit", "1024"},
		{"http.lowSpeedTime", "15"},
		{"gc.auto", "0"},
		{"maintenance.auto", "false"},
		{"pack.threads", "1"},
		{"index.threads", "1"},
		{"protocol.version", "0"},
		{"submodule.recurse", "false"},
	}
	if proxy != "" {
		env = append(env, "GIT_ALLOW_PROTOCOL=https", "OPPSAI_GIT_PROXY="+proxy)
	} else {
		env = append(env, "GIT_ALLOW_PROTOCOL=")
	}
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(settings)))
	for i, setting := range settings {
		index := strconv.Itoa(i)
		env = append(env, "GIT_CONFIG_KEY_"+index+"="+setting[0], "GIT_CONFIG_VALUE_"+index+"="+setting[1])
	}
	return env
}

func gitCommand(ctx context.Context, directory string, env []string, args ...string) *exec.Cmd {
	settings := []string{"--as=805306368:805306368", "--cpu=35:35", "--fsize=67108864:67108864", "--", gitExecutable}
	cmd := exec.CommandContext(ctx, prlimit, append(settings, args...)...)
	cmd.Dir, cmd.Env = directory, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return os.ErrProcessDone
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func createEmptyProject(workspace *os.Root, target string) error {
	private, err := workspaceStageRoot(workspace)
	if err != nil {
		return err
	}
	defer private.Close()
	stage := rand.Text()
	if err := private.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer private.RemoveAll(stage)
	if err := changeDirectoryMode(private, stage, 0770); err != nil {
		return err
	}
	return renameClone(private, stage, workspace, target)
}

func workspaceStageRoot(workspace *os.Root) (*os.Root, error) {
	const stagePath = ".oppsai"
	err := workspace.Mkdir(stagePath, 0700)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := workspace.Lstat(stagePath)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || !ownedByDashboard(info) {
		return nil, errCloneUnavailable
	}
	stage, err := workspace.OpenRoot(stagePath)
	if err != nil {
		return nil, err
	}
	openedInfo, err := stage.Stat(".")
	if err != nil || !os.SameFile(info, openedInfo) {
		stage.Close()
		return nil, errCloneUnavailable
	}
	return stage, nil
}

func archiveWorktree(ctx context.Context, cancel context.CancelFunc, source string, env []string, dest *os.Root) error {
	cmd := gitCommand(ctx, source, env, "archive", "--format=tar", "HEAD")
	output, err := cmd.StdoutPipe()
	if err != nil {
		return errCloneFailed
	}
	if err := cmd.Start(); err != nil {
		return errCloneFailed
	}
	raw := &io.LimitedReader{R: output, N: maxTreeBytes + (8 << 20)}
	err = materializeArchive(ctx, dest, raw)
	if err != nil || raw.N == 0 {
		cancel()
	}
	if waitErr := cmd.Wait(); err != nil || waitErr != nil || raw.N == 0 {
		return errCloneFailed
	}
	return nil
}

func materializeArchive(ctx context.Context, dest *os.Root, source io.Reader) error {
	archive := tar.NewReader(source)
	var count int
	var size int64
	for {
		entry, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil || ctx.Err() != nil {
			return errCloneFailed
		}
		count++
		if entry.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := strings.TrimSuffix(entry.Name, "/")
		if count > maxTreeFiles || !safeTreePath(name) || entry.Size > maxTreeFile || entry.Size > maxTreeBytes-size {
			return errCloneFailed
		}
		size += entry.Size
		switch entry.Typeflag {
		case tar.TypeDir:
			err = sharedDirectory(dest, name)
		case tar.TypeReg:
			err = writeCloneFile(dest, name, entry.Mode&0111 != 0, archive)
		default:
			// Symlinks, hard links, submodules and special files are outside the supported worktree format.
			return errCloneFailed
		}
		if err != nil {
			return err
		}
	}
}

func safeTreePath(name string) bool {
	if name == "." || !filepath.IsLocal(name) || path.Clean(name) != name ||
		len(name) > 4096 || strings.ContainsRune(name, '\\') || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".oppsai") {
			return false
		}
	}
	return true
}

func sharedDirectory(root *os.Root, name string) error {
	if name == "." {
		return nil
	}
	if err := root.Mkdir(name, 0770); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return changeDirectoryMode(root, name, 0770)
}

func changeDirectoryMode(root *os.Root, name string, mode os.FileMode) error {
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Chmod(mode)
}

func writeCloneFile(dest *os.Root, name string, executable bool, source io.Reader) error {
	if err := sharedDirectory(dest, path.Dir(name)); err != nil {
		return err
	}
	file, err := dest.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, source)
	mode := os.FileMode(0660)
	if executable {
		mode = 0770
	}
	return errors.Join(copyErr, file.Chmod(mode), file.Close())
}

func copyGitMetadata(ctx context.Context, dest *os.Root, gitDirectory string) error {
	entries := 0
	var size int64
	return filepath.WalkDir(gitDirectory, func(source string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		entries++
		if entries > maxTreeFiles || ctx.Err() != nil {
			return errCloneFailed
		}
		relative, err := filepath.Rel(gitDirectory, source)
		if err != nil {
			return err
		}
		target := path.Join(".git", relative)
		switch target {
		case ".git/hooks":
			return filepath.SkipDir
		case ".git/objects/info/alternates", ".git/objects/info/http-alternates":
			return nil
		}
		if entry.IsDir() {
			return sharedDirectory(dest, target)
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxTreeBytes-size {
			return errCloneFailed
		}
		size += info.Size()
		file, err := os.Open(source)
		if err != nil {
			return err
		}
		defer file.Close()
		return writeCloneFile(dest, target, false, file)
	})
}

func (h Handler) publishProject(ctx context.Context, name, target, runtime string, workspace, private *os.Root, stage string, stageRoot *os.Root) (Project, error) {
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	project, err := registerProject(ctx, tx, name, target, runtime)
	if err != nil {
		return Project{}, err
	}
	if err := changeDirectoryMode(stageRoot, ".", 0770); err != nil {
		return Project{}, err
	}
	if err := renameClone(private, stage, workspace, target); err != nil {
		return Project{}, err
	}
	if err := tx.Commit(); err != nil {
		// The complete folder may already be in use. Leave it available for manual import.
		return Project{}, errUnregistered
	}
	return project, nil
}

func renameClone(from *os.Root, stage string, to *os.Root, path string) error {
	source, err := from.Open(".")
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := to.Open(".")
	if err != nil {
		return err
	}
	defer target.Close()
	err = unix.Renameat2(int(source.Fd()), stage, int(target.Fd()), path, unix.RENAME_NOREPLACE)
	if errors.Is(err, os.ErrExist) {
		return pathConflict
	}
	return err
}

func registerProject(ctx context.Context, tx *sql.Tx, name, path, runtime string) (Project, error) {
	var existing bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE path=?)", path).Scan(&existing); err != nil {
		return Project{}, err
	}
	if existing {
		return Project{}, pathConflict
	}
	return insertProject(ctx, tx, name, path, runtime)
}
