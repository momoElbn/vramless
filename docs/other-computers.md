> Part of the [Vramless documentation](../README.md#documentation).

# Work on another computer

The [desktop app](desktop.md) can use another of your computers in two ways:

| | On your laptop | On the desktop at home |
|---|---|---|
| **Use only its model** | Your projects, the agents, git and the terminal | The model |
| **Work there** | The window, with the projects of both in its sidebar | Everything else: its projects, the agents, the terminal, git and the models |

Install Vramless on both, in the same version.

## Connect them

1. **On the computer with your projects,** open **Settings**, find **Other computers** and turn on **Let my other computers use this one**. It shows a code and the addresses of this computer: one for **At home** and, with Tailscale, one for **Anywhere**. Windows asks once about the network: allow private networks.
   To use this computer after a restart too, also turn on **Start Vramless when I log in to this computer**. It is off at first.
2. **On the other one,** open **Settings**, find **Other computers** and press **Connect** next to **Use another computer**. Enter one of the addresses and the code. macOS may ask whether Vramless may find devices on your network: allow it.

The code works once, for ten minutes. The two computers then know each other, and you don't need a code again.

Its projects are now in your sidebar. The app also asks what you want: **Use its model** or **Open**. To change your mind later, open **Settings**, find the computer under **Other computers** and press **Use**.

## Use only its model

Start your model server on the desktop. Its Vramless finds it, and your laptop's asks for it: there is no address to enter and no port to open for the model. It shows up in the model menu under the desktop's name, and as a helper's model if you [use helpers](own-models.md#let-one-model-lead-and-another-work).

- **Your code** stays on the laptop. What the agent sends to the model goes to the desktop, encrypted, and no further.
- **When the desktop is off,** the task says so. Choose another model, or turn it on and send your message again.
- **Another model or context there?** The laptop notices when you come back to its window.

## Work there

The sidebar lists the projects of all your paired computers, each computer under its own name. Open a task there, or start one with **+**, and it runs on that computer: its agents, its terminal, its files and its models. The top of the page names the computer when it isn't the one in front of you.

- **Going back and forth** loses nothing: what you were typing and the terminals wait where you left them, and the agents go on.
- **A new task** can go to any of them. Choose the project under the message box, and what you wrote goes along.
- **When a task on another computer finishes** or needs your approval, the sidebar shows it. A notification says so when you're in another program.
- **Pull requests, issues, skills, the GPU and the settings** are those of the computer you're on. Each has its own accounts.
- **Your files stay where they are.** Nothing is copied from one computer to the other. For the same project on both, use git as usual.

> [!WARNING]
> A paired computer can run any command on this one, as with SSH. Only pair your own, and remove one you lose: **Settings**, **Other computers**, **Remove**.

## Without a window

For a computer without a screen, or from a terminal:

| Command | What it does |
|---|---|
| `vramless host --install` | Lets your other computers in, from sign-in to sign-out, and prints an address and a code |
| `vramless host --code` | Prints a new code |
| `vramless host --uninstall` | Ends it. The computers stay paired |

On Linux it runs while you are signed in. `loginctl enable-linger` keeps it running without that.

## From outside your home

On a project of another computer, `! ` and a command runs there. `! aws sso login` would open its page on that computer, where you aren't: `! aws sso login --use-device-code` prints an address and a code that you can open where you are.

Vramless only listens on private addresses, and never opens a port in your router. To reach your desktop from elsewhere, put both computers on a private network such as [Tailscale](https://tailscale.com). Sign in to it on both with the same account. Do it before you connect them, and the app finds the right address by itself. If they are connected already, open Vramless on both while they are at home once, and your laptop learns the new address.

## Good to know

- **When the line drops,** the agents go on. The window says so, and shows what happened once the line is back. A task that needs an approval waits for you.
- **After you close the window** on the computer with your projects, the app goes on for the others, also while the screen is locked. Its icon in the tray, or in a Mac's menu bar, says who is connected. It also stays while the app [watches a pull request](desktop.md#have-a-pull-request-looked-after). **Turn off** in its menu ends that. Windows first puts a new icon behind the arrow **^**: drag it next to the clock to see it all the time. On Linux the icon needs `libayatana-appindicator3` and a desktop with a tray.
- **After a restart** open Vramless on that computer again, or have it start by itself: **Settings**, **Other computers**, **Start Vramless when I log in to this computer**. Either way someone has to log in there first. Logging out ends it.
- **The computer has to be on.** Turn off its automatic sleep: Vramless can't wake it.
- **Signing in** to AWS, Claude, OpenAI, Google or OpenRouter is done on the computer that uses the account. GitHub and Copilot work from both.
- **Update both.** **Settings**, **Other computers** shows the version on each computer, and which one to update.
- **It doesn't connect?** The message says what to do. The usual reasons:
  - **On a Mac,** the system keeps Vramless off your network. In **System Settings**, **Privacy & Security**, **Local Network**, turn it on.
  - **The Tailscale address** only works when Tailscale is on, on both, with the same account.
  - **At home,** both have to be on the same network, and not on a guest one. The firewall has to allow Vramless on port 47821.
