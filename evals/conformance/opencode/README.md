# What opencode sends

`tools.json` and `system.txt` are what opencode 2.7.0 (`@opencode/cli-linux-x64`) sent to a stub server for `opencode run --standalone -m vramless/dev-tiny "list the files"`, in an empty project with a fresh home directory. They are opencode's, under the MIT licence in `LICENSE`.

Changed in `system.txt`: the model's name, and the project's folder, which is `/home/dev/shop`. Nothing is changed in `tools.json`.

A new version of these files changes the suite's version, so results from before and after it aren't compared.
