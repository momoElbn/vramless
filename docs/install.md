# Install, upgrade and remove

> Part of the [Vramless documentation](../README.md#documentation).

You need an [AWS account](https://aws.amazon.com/); the app can start making one. Everything else is in the download, or a button in the app installs it.

## The app

| Your computer | Download | With a package manager |
|---|---|---|
| **macOS** 12 or later | [Vramless-macOS.dmg](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-macOS.dmg), but Homebrew is easier | **`brew install momoelbn/tap/vramless`** |
| **Windows 11** | [Vramless-Windows-x64-Setup.exe](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Windows-x64-Setup.exe) | `scoop install vramless` ([below](#windows-11-with-scoop)) |
| Windows 11 on Arm | [Vramless-Windows-arm64-Setup.exe](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Windows-arm64-Setup.exe) | the same |
| **Debian, Ubuntu** | [amd64](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Linux-amd64.deb) or [arm64](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Linux-arm64.deb) `.deb` | `sudo apt install ./Vramless-Linux-amd64.deb` |
| **Fedora** | [amd64](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Linux-amd64.rpm) or [arm64](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Linux-arm64.rpm) `.rpm` | `sudo dnf install ./Vramless-Linux-amd64.rpm` |

Then open Vramless from your applications. [The desktop app](desktop.md) says what comes next.

**macOS.** Install it with [Homebrew](https://brew.sh): the app then opens without a warning. Without Homebrew, open the disk image and drag Vramless to Applications. macOS blocks it the first time, since Apple hasn't checked it: press **Done**, open System Settings, then Privacy & Security, and press **Open Anyway**. You do this once.

**Windows.** It installs for you alone, without administrator rights. If SmartScreen says "Windows protected your PC", press **More info**, then **Run anyway**: the setup program isn't signed yet. `winget install momoelbn.vramless` will work once Microsoft has approved the package.

If an antivirus stops or removes Vramless, see [below](#if-an-antivirus-removes-vramless).

**Linux.** The window needs WebKitGTK, which the package brings, and the gateway needs a systemd user session.

`checksums.txt` in each [release](https://github.com/momoElbn/vramless/releases) has the SHA-256 of every download.

## The command

`vramless`, for a terminal and your own editor, is part of every download above. Homebrew, Scoop, the Windows setup and the Linux packages put it on your PATH; open a new terminal afterwards. If you used the macOS disk image, install it from the app: Settings, then **Your own editor**.

```sh
vramless init     # once: checks your account and asks a few questions
vramless up       # each session: wakes the GPU and opens opencode
```

In a terminal it uses your own [opencode](https://opencode.ai) 2.x, or the one the app installed. For AWS it uses the app's sign-in, or yours (`aws login`, `aws sso login` or `aws configure`).

### Windows 11, with Scoop

```powershell
scoop bucket add vramless https://github.com/momoElbn/scoop-bucket
scoop install vramless
```

This installs the app, which is then in the Start menu, and the command.

The gateway runs as a Scheduled Task of your own account (`Vramless\gateway-<stack>`). It starts when you sign in and needs no administrator rights, and `vramless down` removes it.

### macOS and Linux, from an archive

Each [release](https://github.com/momoElbn/vramless/releases) has archives for macOS and Linux, on arm64 and amd64. An archive holds `vramless`, `vramless-window` (the desktop app's window) and a `linux-amd64` folder with the program it installs on the GPU machine: keep them together.

```sh
P=linux_amd64      # or linux_arm64, darwin_arm64, darwin_amd64
V=$(curl -fsSL https://api.github.com/repos/momoElbn/vramless/releases/latest | sed -n 's/.*"tag_name": *"v\([^"]*\)".*/\1/p')
curl -fsSLO https://github.com/momoElbn/vramless/releases/download/v$V/vramless_${V}_$P.tar.gz
curl -fsSLO https://github.com/momoElbn/vramless/releases/download/v$V/checksums.txt
sha256sum --ignore-missing -c checksums.txt        # on macOS: shasum -a 256 --ignore-missing -c checksums.txt
mkdir -p ~/.local/share/vramless ~/.local/bin
tar -xzf vramless_${V}_$P.tar.gz -C ~/.local/share/vramless
ln -sf ~/.local/share/vramless/vramless ~/.local/bin/vramless   # ~/.local/bin must be on your PATH
vramless --version
```

On Linux the app's window needs WebKitGTK 4.1 (`libwebkit2gtk-4.1-0` on Debian and Ubuntu, `webkit2gtk4.1` on Fedora). `vramless app` opens it, and adds Vramless to your applications.

### Windows 11, from a zip

There is a `windows_amd64` and a `windows_arm64` zip. Keep the `linux-amd64` folder next to `vramless.exe`.

```powershell
$P = "windows_amd64"
$V = (Invoke-RestMethod https://api.github.com/repos/momoElbn/vramless/releases/latest).tag_name.TrimStart("v")
Invoke-WebRequest "https://github.com/momoElbn/vramless/releases/download/v$V/vramless_${V}_$P.zip" -OutFile vramless.zip
Invoke-WebRequest "https://github.com/momoElbn/vramless/releases/download/v$V/checksums.txt" -OutFile checksums.txt
(Get-FileHash vramless.zip -Algorithm SHA256).Hash.ToLower()   # must match this zip's line in checksums.txt
Expand-Archive vramless.zip -DestinationPath "$HOME\vramless"
[Environment]::SetEnvironmentVariable("Path", "$([Environment]::GetEnvironmentVariable('Path', 'User'));$HOME\vramless", "User")
```

## Upgrade

The app says when there is a new version. From the macOS disk image or the Windows setup program, press it: the app updates itself and opens again. Otherwise close the app, then install the new one the way you installed the first:

```sh
brew upgrade vramless
```

With Scoop, the first command refreshes its list of versions:

```powershell
scoop update
scoop update vramless
```

Without a package manager, run the new setup program or install the new package.

A gateway that is already running keeps its old version until the next start of the GPU, or the next `vramless up`. `vramless status` warns when that is the case.

## If an antivirus removes Vramless

On Windows, an antivirus such as Bitdefender may stop Vramless for what it does, and put its files in quarantine. The app then closes and doesn't open any more. Agents run commands for you, and when you [let your other computers in](other-computers.md), Vramless listens on your private network, and starts when you log in if you turned that on. The programs also [aren't signed yet](code-signing.md).

1. **Be sure that it is ours.** You got it from this page, Scoop or the app's own update. If not, leave it in quarantine.
2. **Restore it** from the antivirus's quarantine: the programs, and the files in `.vramless`, where your settings are.
3. **Allow `vramless.exe`**, also for what the antivirus calls behavior or advanced threats. Once is enough with the setup program, which keeps it in one place: `%LOCALAPPDATA%\Programs\Vramless\vramless.exe`. With Scoop its path has the version in it, so this is needed again after an update.
4. **Restart the computer.** The antivirus can keep Vramless's files shut until then.
5. **If it still doesn't open,** run the setup program again, or `scoop reset vramless`. Windows may have pointed the shortcut at an older version.

Then tell the antivirus's maker that it was a false alarm: that helps everyone else.

## Remove

Delete what is in AWS first: AWS goes on billing its storage. In the app, open Settings and press **Delete** next to "Delete from AWS". In a terminal:

```sh
vramless down --remove     # the stack and its keys; keeps the model weights
vramless down --purge      # the same, and the weights too
```

If your [other computers](other-computers.md) use this one, run `vramless host --uninstall` too.

Then remove the program: `brew uninstall vramless`, drag Vramless to the Trash, Installed apps in Windows' settings, `scoop uninstall vramless`, `sudo apt remove vramless` or `sudo dnf remove vramless`.

On a team's stack, `--remove` and `--purge` delete it for everyone. To leave a team, run `vramless team leave`. `vramless down --remove --stack <name>` also deletes a stack that this computer's settings no longer have.

Your settings, your usage history and the tasks' own copies of your code are in `~/.vramless`. Delete that folder last if you don't want them; look in `~/.vramless/worktrees` first for work you haven't pushed.

If you only ran the app from an archive, there is also `~/Applications/Vramless.app` on a Mac, and on Linux `~/.local/share/applications/vramless.desktop` and `~/.local/share/icons/hicolor/256x256/apps/vramless.png`.

On Windows, Vramless also registers its name and icon for notifications. To remove that, in PowerShell:

```powershell
Remove-Item HKCU:\Software\Classes\AppUserModelId\Vramless.Gateway
```
