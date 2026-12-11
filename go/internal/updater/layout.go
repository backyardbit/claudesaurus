package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/install"
)

// Layout is what a release is made of: which asset of a GitHub release it is, what must be in
// the unpacked archive, what has to be installed beside it, and when its folder is ready to run.
type Layout struct {
	// AssetName is the release asset to download for a version.
	AssetName func(version string) string
	// CheckArchive fails unless the unpacked archive in staging is the named version.
	CheckArchive func(ctx context.Context, staging, version string) error
	// InstallDependencies fetches what the archive does not carry. Nil when there is nothing.
	InstallDependencies func(ctx context.Context, staging, nodePath string) error
	// Ready reports whether a folder in the runtime home is a finished install.
	Ready func(root string) bool
}

func (l *Layout) orNode() *Layout {
	if l == nil {
		return NodeLayout(nil, nil)
	}
	return l
}

// NodeLayout is the TypeScript app's release: claudesaurus-VERSION.tar.gz holds the built app,
// and its dependencies (PixelGUI's Electron, Claude Code's adapter) are installed with pnpm
// after unpacking. Nil arguments mean the real pnpm install and the real Electron check; tests
// replace them, as the TypeScript tests do.
func NodeLayout(
	installDependencies func(ctx context.Context, staging, nodePath string) error,
	checkElectron func(root string) bool,
) *Layout {
	if installDependencies == nil {
		installDependencies = installRuntimeDependencies
	}
	if checkElectron == nil {
		checkElectron = install.ElectronIntact
	}
	return &Layout{
		AssetName: func(version string) string { return "claudesaurus-" + version + ".tar.gz" },
		CheckArchive: func(_ context.Context, staging, version string) error {
			var pkg struct {
				Version *string `json:"version"`
			}
			content, err := os.ReadFile(filepath.Join(staging, "package.json"))
			if err != nil {
				return err
			}
			if err := json.Unmarshal(content, &pkg); err != nil || pkg.Version == nil || *pkg.Version != version {
				return fmt.Errorf("Archive package.json version does not match %s.", version)
			}
			if _, err := os.Stat(filepath.Join(staging, "dist", "main.cjs")); err != nil {
				return fmt.Errorf("Archive for %s is missing dist/main.cjs.", version)
			}
			return nil
		},
		InstallDependencies: installDependencies,
		Ready:               func(root string) bool { return install.IsRuntimeReady(root, checkElectron) },
	}
}

// installRuntimeDependencies runs pnpm in a freshly unpacked Node runtime.
func installRuntimeDependencies(ctx context.Context, staging, nodePath string) error {
	if nodePath == "" {
		nodePath = "node"
	}
	temporary := filepath.Join(staging, ".tmp")
	if err := os.MkdirAll(temporary, 0o777); err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	command := exec.CommandContext(ctx, install.BesideNode(nodePath, "npx"), install.PnpmInstallArgs()...)
	command.Dir = staging
	command.Env = install.SetEnv(
		os.Environ(),
		"TMPDIR", temporary,
		"PATH", filepath.Dir(nodePath)+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	err := command.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("pnpm exited with status %d", exit.ExitCode())
	}
	return err
}

// GoAssetName is a Go release's archive for a platform: claudesaurus-VERSION-OS-ARCH.tar.gz,
// with Go's names for both (darwin or linux; arm64 or amd64).
func GoAssetName(version, goos, goarch string) string {
	return "claudesaurus-" + version + "-" + goos + "-" + goarch + ".tar.gz"
}

// versionCheckTimeout bounds how long a freshly unpacked program may take to print its version.
const versionCheckTimeout = 10 * time.Second

// GoLayout is a Go build's release: one archive per platform holding bin/claudesaurus, with
// nothing to install afterwards. The unpacked program is asked for its version, which also shows
// that it runs on this machine. Other panes see the folder as ready once the program is in it.
func GoLayout() *Layout {
	return &Layout{
		AssetName: func(version string) string {
			return GoAssetName(version, runtime.GOOS, runtime.GOARCH)
		},
		CheckArchive: func(ctx context.Context, staging, version string) error {
			if !install.IsGoRuntimeReady(staging) {
				return fmt.Errorf("Archive for %s is missing bin/claudesaurus.", version)
			}
			ctx, cancel := context.WithTimeout(ctx, versionCheckTimeout)
			defer cancel()
			command := exec.CommandContext(ctx, install.GoBinary(staging), "--version")
			// Delegated, so the new program answers itself instead of handing over to an
			// installed one.
			command.Env = install.SetEnv(
				install.EnvWithoutResumeToken(os.Environ()),
				"CLAUDESAURUS_DELEGATED", "1",
			)
			output, err := command.Output()
			if err != nil {
				return fmt.Errorf("Archive for %s does not run here: %v", version, err)
			}
			if strings.TrimSpace(string(output)) != version {
				return fmt.Errorf("Archive program version does not match %s.", version)
			}
			return nil
		},
		Ready: install.IsGoRuntimeReady,
	}
}
