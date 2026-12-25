# Voice To Text

A Windows desktop application for system-wide speech-to-text. Dictate naturally and have recognized text inserted into the currently focused application, without switching windows or copying text manually.

The application is focused on Hungarian speech recognition and also includes keyboard automation, custom macros, application-specific behavior, and automatic update checks.

## Features

- **System-wide dictation** — activate speech recognition with a configurable keyboard shortcut.
- **Flexible activation** — choose between press-and-hold and toggle modes, with optional automatic release.
- **Text output** — insert recognized text by pasting or by simulating individual keystrokes.
- **Keyboard backends** — use the Windows API or the optional Interception backend.
- **Custom vocabulary** — provide words and phrases to help speech recognition handle specific names and terminology.
- **Window restrictions** — optionally limit dictation output to an allowlist of applications.
- **Macros** — define reusable text snippets, output prefixes, and nested macro references.
- **Commands** — control supported application features using voice or text commands.
- **MTA:SA support** — includes console input mode and optional configurable game chat prefix handling.
- **Feedback** — configurable activation sounds and spoken feedback.
- **Activity log** — view application activity and optionally save logs to files.
- **Automatic update checks** — check GitHub Releases on startup and periodically, with manual update installation.

## Download and installation

1. Open the [latest GitHub Release](https://github.com/energypatrikhu/voice-to-text-gui/releases/latest).
2. Download `voice-to-text.exe`.
3. Run the executable.

Voice To Text is distributed as a portable application. There is no installer or installation wizard.

On first startup, the application prepares its speech recognition and speech feedback resources. An internet connection is required for the initial download of these resources.

The application stores its settings and other user data separately from the executable, so you can keep the executable wherever you prefer.

## Getting started

1. Start Voice To Text.
2. Open **Settings → Input** and configure your activation shortcut.
3. Choose whether dictation should activate while holding the shortcut or toggle on and off.
4. Open **Settings → Output** and select how recognized text should be inserted.
5. Focus the application where you want the text to appear.
6. Activate dictation, speak, and release or toggle the shortcut to finish.

The default shortcut is `Win + H`. Change it if it conflicts with Windows voice typing or another application.

You can also use **Manual text input** on the home screen to send typed text directly to the currently focused application.

## Settings

### Input

- Configure one or more activation shortcuts.
- Assign an optional output prefix to a shortcut.
- Choose press-and-hold or toggle activation.
- Configure automatic release and its timeout.
- Adjust key input delay.

### Output

- **Paste text** — insert the recognized text through the clipboard.
- **Type characters** — simulate individual keystrokes.
- Configure the additional typing delay.
- Select the keyboard output backend.

The Windows API backend is the default and does not require the Interception driver.

The Interception backend requires its driver to be installed. The application provides a driver installation action in its settings. Restart Windows if requested by the installer.

Typed output uses physical scan codes. Characters that cannot be represented by the active keyboard layout may require paste mode.

### Speech recognition

Add custom words and phrases to help recognition with names, terminology, and other vocabulary.

### Window allowlist

Enable the window allowlist and add the application names or executable paths where dictation output is permitted.

### Feedback

Configure activation and deactivation sounds, custom audio files, spoken feedback, and the application's language.

### MTA:SA

The application provides two independent settings:

- **MTA:SA console input mode** — adapts text output for MTA:SA console input.
- **Game chat prefixes for MTA:SA** — enables the configured game chat text replacements.

These settings can be enabled or disabled independently.

The default phrase mappings are:

| Chat command | Recognized phrases |
| --- | --- |
| `/r` | `rádió chat`, `voki toki`, `rádió` |
| `/b` | `ócsai chat`, `oké chat`, `külső chat`, `bécset`, `pécsett` |
| `/s` | `kiabáló chat`, `ordító chat`, `kiáltás chat`, `felszólító chat` |
| `/me` | `tevékenység`, `cselekedet`, `tett`, `cselekvés`, `me` |
| `/do` | `történés`, `eset`, `esemény`, `do` |
| `/szint` | `szint` |
| `/handsup` | `kezek fel` |
| `/fallfront` | `hasra`, `hasalás` |
| `/fall` | `fekvés` |

You can edit existing mappings, add new chat commands, and configure additional recognized phrases through Settings.

### Updates

The application can check for updates on startup and periodically in the background.

You can configure the check interval, allow prerelease versions, or manually check for updates from **Settings → Updates**.

When an update is available, the application displays an explicit update button. You must press this button to start downloading and installing the update. Updates are never downloaded or installed automatically. The application restarts when the installation is ready.

## Commands

Commands can be entered through dictation or manual text input.

The default command prefix is `!` and the default argument separator is `:`. Both can be changed in **Settings → Commands**.

| Command | Description |
| --- | --- |
| `!activewindow` | Announces the currently focused window. |
| `!mtamode` | Toggles MTA:SA console input mode. |
| `!activebuttons` | Toggles the display of currently pressed buttons. |
| `!exitmta` | Sends the `exit` command to MTA:SA when it is in the foreground. |
| `!exit` | Closes Voice To Text. |
| `!commands` | Writes the available command list to the activity log. |
| `!macro:handler` | Runs the macro matching the specified handler. |

## Macros

Macros let you insert frequently used text without dictating it every time.

Create a macro with:

- **Macro** — the name used to trigger it.
- **Output prefix** — optional text placed before the macro output.
- **Output text** — the text to insert.

For example, create a macro with the handler `greeting` and the output text `Hello, how can I help you?`.

You can trigger it with:

```text
!macro:greeting
```

Macro names are matched without regard to capitalization, spaces, or punctuation.

Macros can also reference other macros using inline syntax:

```text
{!macro:greeting}
```

## Development

### Requirements

- Windows
- Go 1.27.5
- Bun
- [Task](https://taskfile.dev/)
- Wails 3 CLI matching the version specified in `go.mod`

### Common tasks

Run commands from the repository root.

| Command | Description |
| --- | --- |
| `task install` | Install frontend dependencies. |
| `task dev` | Start the application in development mode. |
| `task check` | Run Svelte and TypeScript checks. |
| `task test` | Run Go tests. |
| `task build` | Build the portable Windows application. |

The native speech and keyboard runtime resources are prepared automatically by the relevant tasks.

### Creating a release

Use the release task with a semantic version increment:

```powershell
task release -- patch
```

Other supported increments are `minor` and `major`.

The task creates and pushes the next version tag. GitHub Actions builds the Windows application and publishes the executable and its SHA-256 checksum to a GitHub Release.

Ordinary commits do not trigger the release build.

## License

See the repository's license information.
