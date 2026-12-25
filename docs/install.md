# Install, upgrade and remove

> Part of the [Vramless documentation](../README.md#documentation).

You need an AWS account with credentials on your computer (`aws sso login` or `aws configure`) and [opencode](https://opencode.ai) 2.x.

## macOS and Linux, with Homebrew

```sh
brew install momoelbn/tap/vramless
```

## macOS and Linux, from an archive

Each [release](https://github.com/momoElbn/vramless/releases) has archives for macOS and Linux, on arm64 and amd64. An archive holds `vramless` and a `linux-amd64` folder with the program it installs on the GPU machine: keep them together.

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

On Linux the gateway runs as a systemd user service, so you need a systemd user session.

## Windows 11, with Scoop

```powershell
scoop bucket add vramless https://github.com/momoElbn/scoop-bucket
scoop install vramless
```

Open a new terminal afterwards, so that `vramless` is on your PATH. `winget install momoelbn.vramless` will work once Microsoft has approved the package.

The gateway runs as a Scheduled Task of your own account (`Vramless\gateway-<stack>`). It starts when you sign in and needs no administrator rights, and `vramless down` removes it.

## Windows 11, from a zip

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

```sh
brew upgrade vramless      # on Windows: scoop update vramless
vramless up                # restarts the gateway on the new version
```

A gateway that is already running keeps its old version until the next `vramless up`. `vramless status` warns when that is the case.

## Remove

Delete what is in AWS first, then the program:

```sh
vramless down --remove     # the stack and its keys; keeps the model weights
vramless down --purge      # the same, and the weights too
brew uninstall vramless    # on Windows: scoop uninstall vramless
```

On a team's stack, `--remove` and `--purge` delete it for everyone. To leave a team, run `vramless team leave`.

Your settings and usage history are in `~/.vramless`. Delete that folder last if you don't want them.
