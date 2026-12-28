package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/alexgorbatchev/dotfiles/pkg/cliout"
	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/devtools"
	"github.com/alexgorbatchev/dotfiles/pkg/installer"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
	"github.com/alexgorbatchev/dotfiles/pkg/orchestrator"
	"github.com/alexgorbatchev/dotfiles/pkg/toolbatch"
	"github.com/spf13/cobra"
)

func configureInstallerForUpdate(inst installer.Installer, toolDestDir string, projCfg *config.ProjectConfig) {
	installer.SetGitHubSettings(inst, installer.NewGitHubSettings(projCfg))
	installer.SetCargoSettings(inst, installer.NewCargoSettings(projCfg))

	switch instInstance := inst.(type) {
	case *installer.GitHubInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.GiteaInstaller:
		instInstance.BinDir = toolDestDir
		if projCfg.Paths.GeneratedDir != "" {
			instInstance.CacheDir = filepath.Join(projCfg.Paths.GeneratedDir, "cache", "gitea-api")
		}
	case *installer.CargoInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.CurlBinaryInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.CurlScriptInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.CurlTarInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.DmgInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.ManualInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.ZshPluginInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.PkgInstaller:
		instInstance.BinDir = toolDestDir
	case *installer.UvInstaller:
		instInstance.BinDir = toolDestDir
	}
}

// updateLogs are the loggers update writes through: progress for the checking and
// installing a run does, and report for what became of each tool (pinned, already up
// to date, about to move to a release, updated, or not checkable upstream).
type updateLogs struct {
	progress *logger.Logger
	report   *logger.Logger
}

// newUpdateLogs returns the loggers for an update that logs through log. Outside shim
// mode both are log. A shim's @update prints nothing of its own, so in shim mode what
// became of the tool is the only answer its user gets: report is kept at the default
// level while progress, like the rest of the run, stays as quiet as --shim-mode made it.
// Errors reach the user in either mode, since even a quiet logger writes them.
func newUpdateLogs(log *logger.Logger, w io.Writer, shimMode bool) updateLogs {
	if !shimMode {
		return updateLogs{progress: log, report: log}
	}
	return updateLogs{progress: log, report: newLogger(w, logger.LogLevelDefault)}
}

// withTag returns the loggers for messages about one tool.
func (l updateLogs) withTag(tag string) updateLogs {
	return updateLogs{progress: l.progress.WithTag(tag), report: l.report.WithTag(tag)}
}

// refusePinned reports whether update leaves tool alone because its configuration pins
// a version (config.ToolConfig.UpdateRefusal), and logs why when it does. It runs before
// the tool's update check, so a pinned tool is neither checked nor reinstalled, with or
// without --force.
func refusePinned(toolLog *logger.Logger, tool *config.ToolConfig) bool {
	reason, refused := tool.UpdateRefusal()
	if refused {
		toolLog.Info(logger.Message(reason))
	}
	return refused
}

// announceUpdate logs why the tool is about to be reinstalled: as a warning when its
// installer could not check upstream, since the tool is reinstalled unchecked.
func announceUpdate(toolLog *logger.Logger, tool *config.ToolConfig, plan orchestrator.UpdatePlan) {
	msg := logger.Message(plan.Announcement(tool))
	if plan.Status == orchestrator.CheckStatusUnsupported {
		toolLog.Warn(msg)
		return
	}
	toolLog.Info(msg)
}

// planBatchUpdate answers what updating everything does for tool: the plan to reinstall
// it, or nil when update leaves it alone. Only a disabled tool (as install and check skip
// it), a tool with no installation method, which has nothing to update, or one with no
// installation record is left alone without a word; any other reason is logged. A tool
// that cannot be checked is logged with the cause and answered with ErrSilent.
func planBatchUpdate(ctx context.Context, services *Services, devStore *devtools.Store, toolLogs updateLogs, tool *config.ToolConfig, force bool) (*orchestrator.UpdatePlan, error) {
	dev, err := devStore.Lookup(tool.Name)
	if err != nil {
		toolLogs.report.Error(logger.Message(err.Error()))
		return nil, ErrSilent
	}
	if dev != nil {
		toolLogs.report.Info("Preserving development override; use tool dev off to resume managed updates")
		return nil, nil
	}
	if tool.Disabled || tool.InstallationMethod == "" {
		return nil, nil
	}
	installed, err := services.Registry.GetToolInstallation(ctx, tool.Name)
	if err != nil {
		toolLogs.report.Error(installationReadFailed(err))
		return nil, ErrSilent
	}
	if installed == nil {
		return nil, nil
	}

	if !tool.UpdateCheckEnabled() {
		toolLogs.report.Info(logger.Message("Skipping update: update checks are disabled in configuration"))
		return nil, nil
	}

	if refusePinned(toolLogs.report, tool) {
		return nil, nil
	}

	// The load rejects a method no installer handles, so a lookup that fails
	// here is an internal error, as in tool check.
	inst, err := services.Installers.Get(tool.InstallationMethod)
	if err != nil {
		toolLogs.report.Error(logger.Message(fmt.Sprintf("getting installer for %q: %v", tool.Name, err)))
		return nil, ErrSilent
	}

	toolDestDir := filepath.Join(services.ProjectConfig.Paths.BinariesDir, tool.Name, "current")
	configureInstallerForUpdate(inst, toolDestDir, services.ProjectConfig)

	// A failed check is not bypassed by --force, as for a named tool.
	res, err := inst.CheckUpdate(ctx, tool)
	plan, err := orchestrator.PlanUpdate(tool, installed.Version, res, err, force)
	if err != nil {
		toolLogs.report.Error(updateCheckFailed(err))
		return nil, ErrSilent
	}

	// Unlike updating one named tool, updating everything does not reinstall a
	// tool nothing could check unless --force asks for it.
	if plan.Status == orchestrator.CheckStatusUnsupported && !force {
		toolLogs.report.Warn(logger.Message(orchestrator.UpdateCheckUnsupportedMessage(tool)))
		return nil, nil
	}
	if !plan.Reinstall() {
		if plan.Status == orchestrator.CheckStatusAheadOfLatest {
			toolLogs.report.Info(logger.Message(orchestrator.AheadOfLatestMessage(plan.InstalledVersion, plan.LatestVersion)))
		}
		return nil, nil
	}
	return &plan, nil
}

// applyBatchUpdate reinstalls tool as plan says and logs what became of it. A failed
// reinstall is logged with the cause and answered with ErrSilent.
func applyBatchUpdate(ctx context.Context, services *Services, toolLogs updateLogs, tool *config.ToolConfig, plan orchestrator.UpdatePlan) error {
	announceUpdate(toolLogs.report, tool, plan)
	recorded, err := services.Orchestrator.ApplyUpdate(ctx, tool, services.ProjectConfig, plan)
	if err != nil {
		toolLogs.report.Error(logger.Message(fmt.Sprintf("Updating%s failed: %v", plan.TargetDescription(), err)))
		return ErrSilent
	}
	toolLogs.report.Info(logger.Message(plan.Completion(recorded)))
	return nil
}

// selectUpdates asks which updates to install. Tests replace it, since go test never
// runs on a terminal.
var selectUpdates = cliout.MultiSelect

// updateArgs accepts any tool names, except with --interactive, whose menu is what names
// the tools.
func updateArgs(cmd *cobra.Command, args []string) error {
	if interactive, _ := cmd.Flags().GetBool("interactive"); interactive && len(args) > 0 {
		return errors.New("--interactive chooses the tools from a menu and takes no tool names")
	}
	return nil
}

// addUpdateFlags declares the flags of tool update on cmd, which is it or its root alias.
func addUpdateFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("shim-mode", false, "Used by shims running @update: report the outcome without progress output")
	cmd.Flags().BoolP("force", "f", false, "Force re-download and re-installation even if already up to date")
	cmd.Flags().BoolP("interactive", "i", false, "Choose which available updates to install from a menu")
	cmd.MarkFlagsMutuallyExclusive("interactive", "force")
	cmd.MarkFlagsMutuallyExclusive("interactive", "shim-mode")
}

// availableUpdate is a tool the interactive menu offers and the plan that updates it.
type availableUpdate struct {
	tool *config.ToolConfig
	plan orchestrator.UpdatePlan
}

// menuCell keeps s in its own cell and row: a recorded version can be anything a tool
// printed, so each run of whitespace and control characters becomes one space.
func menuCell(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
}

// updateMenuRows describes each update on a line of its own, in aligned columns.
func updateMenuRows(updates []availableUpdate) []string {
	var sb strings.Builder
	w := tabwriter.NewWriter(&sb, 0, 0, 2, ' ', 0)
	for i, u := range updates {
		if i > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "%s\t%s -> %s\t%s", menuCell(u.tool.Name), menuCell(u.plan.InstalledVersion), menuCell(u.plan.LatestVersion), menuCell(u.tool.InstallationMethod))
	}
	w.Flush() // A strings.Builder never fails a write.
	return strings.Split(sb.String(), "\n")
}

// updateInteractively checks every tool as updating everything does, then installs the
// available updates the user picks from a menu. A tool that cannot be checked or updated
// is logged with the cause and fails the command once the others are done.
func updateInteractively(ctx context.Context, cmd *cobra.Command, services *Services, devStore *devtools.Store, logs updateLogs) error {
	var updates []availableUpdate
	var result error
	for i, tool := range services.ToolConfigs {
		if err := ctx.Err(); err != nil {
			return err
		}
		toolLogs := logs.withTag(tool.Name)
		toolLogs.progress.Info(logger.Message(fmt.Sprintf("Checking (%d/%d)...", i+1, len(services.ToolConfigs))))
		plan, err := planBatchUpdate(ctx, services, devStore, toolLogs, tool, false)
		if err != nil {
			result = err
		} else if plan != nil {
			updates = append(updates, availableUpdate{tool: tool, plan: *plan})
		}
	}
	if len(updates) == 0 {
		logs.report.Info("No updates available")
		return result
	}

	selected, err := selectUpdates(ctx, cmd.InOrStdin(), cmd.ErrOrStderr(), "Select tools to update", updateMenuRows(updates))
	if errors.Is(err, cliout.ErrCancelled) {
		logs.report.Info("Update cancelled")
		return result
	}
	if err != nil {
		return fmt.Errorf("selecting updates: %w", err)
	}
	if len(selected) == 0 {
		logs.report.Info("No tools selected")
		return result
	}
	for _, i := range selected {
		if err := ctx.Err(); err != nil {
			return err
		}
		u := updates[i]
		if err := applyBatchUpdate(ctx, services, logs.withTag(u.tool.Name), u.tool, u.plan); err != nil {
			result = err
		}
	}
	return result
}

var toolUpdateCmd = &cobra.Command{
	Use:               "update [tool...]",
	Aliases:           []string{"u"},
	Args:              updateArgs,
	Short:             "Upgrade tools to their latest available release",
	ValidArgsFunction: completeToolNames,
	Long: `Evaluates tool versions and updates software packages if newer versions are available.

When run without arguments, checks all installed tools for updates and installs newer versions if available. When one or more tool names are provided, checks and updates only those tools if they are currently installed. Uninstalled and disabled tools are skipped when batch updating. A tool whose configuration pins a version, with .version() or a version install parameter, is never updated, even with --force; set that version to "latest" to enable updates. An update check whose upstream query fails is not bypassed by --force: a named tool's update fails, and updating everything reports the failure and moves on to the next tool without reinstalling it, then exits non-zero, as it does after any tool it could not update; "dotfiles tool install --force <tool>" reinstalls without checking.`,
	Example: `  # Update all installed tools
  dotfiles tool update

  # Choose which available updates to install
  dotfiles tool update --interactive

  # Update a specific installed tool
  dotfiles tool update ripgrep

  # Force re-download and re-installation even if already up to date
  dotfiles tool update --force ripgrep`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		shimMode, _ := cmd.Flags().GetBool("shim-mode")
		if shimMode {
			logLevel = "quiet"
		}
		interactive, _ := cmd.Flags().GetBool("interactive")
		if interactive && (cliout.IsAgentMode() || !stdioIsTerminal(cmd.InOrStdin(), cmd.ErrOrStderr())) {
			return errors.New("--interactive needs an interactive terminal; name the tools to update instead")
		}
		force, _ := cmd.Flags().GetBool("force")
		if force {
			ctx = config.WithForce(ctx, true)
			ctx = config.WithOverwrite(ctx, true)
		}
		services, err := BootstrapServices(ctx, cfgFile)
		if err != nil {
			return err
		}
		defer services.Close()

		log := GetLogger("update", cmd.ErrOrStderr())
		services.Orchestrator.SetLogger(log)
		logs := newUpdateLogs(log, cmd.ErrOrStderr(), shimMode)
		devStore := devtools.New(services.FS, services.ProjectConfig.Paths.DevToolsDir)
		logs.progress.Info("Evaluating versions and checking for updates...")

		if interactive {
			return updateInteractively(ctx, cmd, services, devStore, logs)
		}

		if len(args) == 0 {
			logs.progress.Info(logger.Message("Checking all configured tools for updates..."))
			failed := false
			// A tool this cannot update is reported with the cause, and the run goes on
			// with the next tool; the command then fails.
			for _, targetTool := range services.ToolConfigs {
				if err := ctx.Err(); err != nil {
					return err
				}
				toolLogs := logs.withTag(targetTool.Name)
				plan, err := planBatchUpdate(ctx, services, devStore, toolLogs, targetTool, force)
				if err == nil && plan != nil {
					err = applyBatchUpdate(ctx, services, toolLogs, targetTool, *plan)
				}
				if err != nil {
					failed = true
				}
			}
			// Every failure was logged where it happened, so main only sets the exit
			// status, as for rm given many files: the run goes on and then fails.
			if failed {
				return ErrSilent
			}
			return nil
		}

		var failures toolbatch.Failures
		for _, toolName := range args {
			if err := ctx.Err(); err != nil {
				return errors.Join(failures.Err(), err)
			}
			targetTool := config.FindTargetTool(services.ToolConfigs, toolName)
			if targetTool == nil {
				failures.Record(logs.report, toolName, fmt.Errorf("tool %q not found in configuration", toolName))
				continue
			}
			dev, err := devStore.Lookup(targetTool.Name)
			if err != nil {
				failures.Record(logs.report, targetTool.Name, err)
				continue
			}
			if dev != nil {
				logs.withTag(targetTool.Name).report.Info("Preserving development override; use tool dev off to resume managed updates")
				continue
			}

			if !targetTool.UpdateCheckEnabled() {
				failures.Record(logs.report, targetTool.Name, fmt.Errorf("tool %q has update checks disabled via updateCheck.enabled", targetTool.Name))
				continue
			}

			installed, err := services.Registry.GetToolInstallation(ctx, targetTool.Name)
			if err != nil {
				failures.Record(logs.report, targetTool.Name, fmt.Errorf("reading the installation of %q: %w", toolName, err))
				continue
			}
			if installed == nil {
				failures.Record(logs.report, targetTool.Name, fmt.Errorf("tool %q is not installed", toolName))
				continue
			}

			toolLogs := logs.withTag(targetTool.Name)
			if refusePinned(toolLogs.report, targetTool) {
				continue
			}

			inst, err := services.Installers.Get(targetTool.InstallationMethod)
			if err != nil {
				failures.Record(logs.report, targetTool.Name, fmt.Errorf("getting installer for %q: %w", targetTool.Name, err))
				continue
			}

			toolDestDir := filepath.Join(services.ProjectConfig.Paths.BinariesDir, targetTool.Name, "current")
			configureInstallerForUpdate(inst, toolDestDir, services.ProjectConfig)

			toolLogs.progress.Info(logger.Message("Checking for updates..."))
			res, err := inst.CheckUpdate(ctx, targetTool)
			plan, err := orchestrator.PlanUpdate(targetTool, installed.Version, res, err, force)
			if err != nil {
				failures.Record(logs.report, targetTool.Name, err)
				continue
			}
			if plan.Reinstall() {
				announceUpdate(toolLogs.report, targetTool, plan)
				recorded, err := services.Orchestrator.ApplyUpdate(ctx, targetTool, services.ProjectConfig, plan)
				if err != nil {
					failures.Record(logs.report, targetTool.Name, fmt.Errorf("updating tool %q%s failed: %w", targetTool.Name, plan.TargetDescription(), err))
					continue
				}
				toolLogs.report.Info(logger.Message(plan.Completion(recorded)))
			} else if plan.Status == orchestrator.CheckStatusAheadOfLatest {
				toolLogs.report.Info(logger.Message(orchestrator.AheadOfLatestMessage(plan.InstalledVersion, plan.LatestVersion)))
			} else {
				toolLogs.report.Info(logger.Message("Already up to date" + versionSuffix(installed.Version, res != nil && res.Cached)))
			}
		}

		return failures.Err()
	},
}

func init() {
	addUpdateFlags(toolUpdateCmd)
}
