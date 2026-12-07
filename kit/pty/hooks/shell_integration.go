package hooks

import (
	"path/filepath"
	"strings"
)

// ShellKind identifies a supported interactive shell for scoped OSC 133 / OSC 7
// shell integration injection.
type ShellKind string

const (
	ShellUnknown ShellKind = ""
	ShellZsh     ShellKind = "zsh"
	ShellBash    ShellKind = "bash"
	ShellFish    ShellKind = "fish"
	ShellPwsh    ShellKind = "pwsh"
)

// DetectShellKind infers the ShellKind from a shell binary path or name.
func DetectShellKind(shellPath string) ShellKind {
	base := strings.ToLower(strings.TrimPrefix(filepath.Base(shellPath), "-"))
	base = strings.TrimSuffix(base, ".exe")
	switch base {
	case "zsh":
		return ShellZsh
	case "bash":
		return ShellBash
	case "fish":
		return ShellFish
	case "pwsh", "powershell":
		return ShellPwsh
	default:
		return ShellUnknown
	}
}

const zshOSCIntegrationScript = `# VibeValley scoped zsh OSC 133 / OSC 7 shell integration
if [[ -z "${_VV_OSC_INSTALLED:-}" ]]; then
  typeset -g _VV_OSC_INSTALLED=1
  typeset -g _VV_OSC_CMD_ACTIVE=0

  _vv_osc7_cwd() {
    builtin printf '\033]7;file://%s%s\007' "${HOST:-localhost}" "${PWD}"
  }

  _vv_osc133_precmd() {
    local _vv_rc=$?
    if (( _VV_OSC_CMD_ACTIVE )); then
      builtin printf '\033]133;D;%d\007' "$_vv_rc"
      _VV_OSC_CMD_ACTIVE=0
    fi
    _vv_osc7_cwd
    builtin printf '\033]133;A\007'
    builtin printf '\033]133;B\007'
  }

  _vv_osc133_preexec() {
    _VV_OSC_CMD_ACTIVE=1
    local _vv_cmd="${1:-}"
    local _vv_esc="${_vv_cmd//\\/\\\\}"
    _vv_esc="${_vv_esc//;/\\x3b}"
    _vv_esc="${_vv_esc//$'\n'/\\x0a}"
    builtin printf '\033]133;C;cmdline=%s\007' "$_vv_esc"
  }

  builtin typeset -ga precmd_functions preexec_functions
  precmd_functions+=(_vv_osc133_precmd)
  preexec_functions+=(_vv_osc133_preexec)
fi
`

const bashOSCIntegrationScript = `# VibeValley scoped bash OSC 133 / OSC 7 shell integration
if [ -z "${_VV_OSC_INSTALLED:-}" ]; then
  _VV_OSC_INSTALLED=1
  _VV_OSC_CMD_ACTIVE=0

  _vv_osc7_cwd() {
    printf '\033]7;file://%s%s\007' "${HOSTNAME:-localhost}" "${PWD}"
  }

  _vv_osc133_prompt_cmd() {
    local _vv_rc=$?
    if [ "$_VV_OSC_CMD_ACTIVE" = "1" ]; then
      printf '\033]133;D;%d\007' "$_vv_rc"
      _VV_OSC_CMD_ACTIVE=0
    fi
    _vv_osc7_cwd
    printf '\033]133;A\007'
    printf '\033]133;B\007'
  }

  _vv_osc133_preexec() {
    if [ "${BASH_COMMAND:-}" = "_vv_osc133_prompt_cmd" ]; then
      return
    fi
    if [ "$_VV_OSC_CMD_ACTIVE" = "0" ]; then
      _VV_OSC_CMD_ACTIVE=1
      printf '\033]133;C;cmdline=%s\007' "${BASH_COMMAND//;/\\x3b}"
    fi
  }

  trap '_vv_osc133_preexec' DEBUG
  if [ -n "${PROMPT_COMMAND:-}" ]; then
    PROMPT_COMMAND="_vv_osc133_prompt_cmd;${PROMPT_COMMAND}"
  else
    PROMPT_COMMAND="_vv_osc133_prompt_cmd"
  fi
fi
`

const fishOSCIntegrationScript = `# VibeValley scoped fish OSC 133 / OSC 7 shell integration
if not set -q _vv_osc_installed
  set -g _vv_osc_installed 1

  function _vv_osc_prompt --on-event fish_prompt
    printf '\033]7;file://%s%s\007' (hostname) "$PWD"
    printf '\033]133;A\007'
    printf '\033]133;B\007'
  end

  function _vv_osc_preexec --on-event fish_preexec
    set -l cmd (string replace -a ';' '\x3b' -- "$argv[1]")
    printf '\033]133;C;cmdline=%s\007' "$cmd"
  end

  function _vv_osc_postexec --on-event fish_postexec
    printf '\033]133;D;%d\007' $status
  end
end
`

const pwshOSCIntegrationScript = `# VibeValley scoped PowerShell OSC 133 / OSC 7 shell integration
if (-not $global:_vvOscInstalled) {
  $global:_vvOscInstalled = $true
  $global:_vvOrigPrompt = $function:prompt
  function global:prompt {
    $rc = if ($?) { 0 } else { if ($null -ne $LASTEXITCODE) { $LASTEXITCODE } else { 1 } }
    $esc = [char]27
    $bel = [char]7
    $cwd = (Get-Location).ProviderPath -replace '\\', '/'
    [Console]::Write("${esc}]133;D;${rc}${bel}")
    [Console]::Write("${esc}]7;file://localhost/${cwd.TrimStart('/')}${bel}")
    [Console]::Write("${esc}]133;A${bel}")
    $out = if ($global:_vvOrigPrompt) { & $global:_vvOrigPrompt } else { "PS> " }
    return "${out}${esc}]133;B${bel}"
  }
}
`

// ShellIntegrationScript returns the non-invasive OSC 133 / OSC 7 injection
// snippet for the given shell, or "" if unsupported.
func ShellIntegrationScript(kind ShellKind) string {
	switch kind {
	case ShellZsh:
		return zshOSCIntegrationScript
	case ShellBash:
		return bashOSCIntegrationScript
	case ShellFish:
		return fishOSCIntegrationScript
	case ShellPwsh:
		return pwshOSCIntegrationScript
	default:
		return ""
	}
}

// ShellIntegrationTemplate returns a declarative TerminalHookTemplate injecting
// OSC 133 / OSC 7 hooks for all supported shells (zsh, bash, fish, pwsh).
func ShellIntegrationTemplate() TerminalHookTemplate {
	return TerminalHookTemplate{
		ID:          "shell-integration",
		Label:       "Shell Integration",
		Description: "Scoped OSC 133 prompt marks and OSC 7 CWD reporting for zsh/bash/fish/pwsh",
		ZshScript:   zshOSCIntegrationScript,
		BashScript:  bashOSCIntegrationScript,
		FishScript:  fishOSCIntegrationScript,
		PwshScript:  pwshOSCIntegrationScript,
	}
}
