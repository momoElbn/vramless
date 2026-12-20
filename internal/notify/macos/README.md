# Vramless.app — the macOS notification helper

`Vramless.app` is a tiny app bundle. macOS shows a notification with the
sender's name and icon, and `osascript` uses **Script Editor**'s, which is
not what we want. This helper has Vramless's own bundle identifier
(`com.vramless.notify`), name and icon (`Vramless.icns`).

The Go code embeds it and copies it to `~/.vramless/Vramless.app` before the
first notification. The binary lives at `Contents/MacOS/Vramless` and takes
the body and title as arguments. It links only AppKit and UserNotifications,
and is checked in as a universal x86_64+arm64 binary, so the Go build stays
CGO-free. Its source is `helper.m`; rebuild it on a Mac with:

    clang -fobjc-arc -arch arm64 -framework Cocoa -framework UserNotifications \
      helper.m -o Vramless-arm64
    clang -fobjc-arc -arch x86_64 -framework Cocoa -framework UserNotifications \
      helper.m -o Vramless-amd64
    lipo -create Vramless-arm64 Vramless-amd64 \
      -output Vramless.app/Contents/MacOS/Vramless

Then sign the bundle. macOS shows nothing from an unsigned or unsealed copy
(the helper prints `not allowed` and exits 1), so this step is not optional:

    rm -rf Vramless.app/Contents/_CodeSignature
    codesign --force --deep -s - -i com.vramless.notify Vramless.app
    codesign --verify --deep --strict -v Vramless.app

`helper.go` embeds the bundle with `all:`, so that `_CodeSignature` comes along
(without the prefix `go:embed` skips names that start with `_`), and installs
every file through a temporary file and a rename: writing over a signed program
in place makes macOS kill it on its next run. `go test ./internal/notify`
checks that the installed copy verifies with `codesign`.

Try it with `vramless notify-test`.
