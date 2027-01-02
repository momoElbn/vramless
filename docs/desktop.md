# The desktop app

> Part of the [Vramless documentation](../README.md#documentation).

The app is where most people use Vramless: your projects, your coding tasks and your GPU in one window. [Install it](install.md), open it, and it takes you through the rest.

<p align="center"><img src="assets/app.png" alt="The Vramless app with sample projects: a task that waits for the approval of a command, its branch, pull request and changes, and the GPU, which is ready." width="900"></p>

## The first time

The app opens on a welcome and asks what should answer your tasks: **Your AI subscription**, **OpenRouter**, **Your own hardware** or **A private GPU in AWS**. You can add the others later. The steps at the top follow from your answer, so without a GPU in AWS you never sign in to AWS. You can go back to an earlier step, skip one, or leave with **Skip setup** and do the rest later in the settings.

1. **Tools.** opencode is the open source agent that reads your code, edits it and runs commands. `gh` is GitHub's command line tool. Press **Install** next to what your computer doesn't have. Vramless uses your own opencode when it is recent enough.
2. **Models**, for a subscription or your own hardware. Connect an account you pay for, such as Claude, OpenAI, Google or GitHub Copilot, or a model server on your own computer. See [The models you already have](own-models.md).
3. **OpenRouter**, for a subscription or OpenRouter. Paste a key from [OpenRouter](https://openrouter.ai/settings/keys) and pick a model: it answers your tasks, or takes over when your plan reaches its limit. See [OpenRouter](own-models.md#openrouter).
4. **AWS**, for a GPU in AWS. Press **Sign in with AWS**. Your browser opens AWS's page, and the window goes on when you're done. If your company gives you AWS access, choose **Through your company** and enter its address, such as `company.awsapps.com/start`. New to AWS? **Create an account** starts there.
5. **GitHub.** Press **Connect GitHub**, and enter the code that the app shows you on GitHub's page.
6. **GPU**, for a GPU in AWS. If your AWS account has a team, the app offers to join it: see [Share a GPU with your team](#share-a-gpu-with-your-team). For a GPU of your own, pick a GPU and a region. Each has a score from 1 to 10, how likely AWS is to have one for you now, and its price an hour. If your data must stay in Canada, turn on **Keep my data in Canada**.
   A frontier model helps your GPU. **What it does** is yours to choose: answer while the GPU starts or is busy (fallback), plan (hybrid), both or neither.
   Then press **Start**. This is where AWS starts billing. To start later, press **Save**: **Start** is then on the card at the bottom left. The GPU takes a while to be ready, longer the first time because the model is copied to your account. A frontier model answers in the meantime.

A new AWS account has no GPU quota. The setup says so and links to AWS's request, which takes minutes to days. Until then you can save your choice. The setup starts from a GPU and a context that your quota allows, and what needs more is grey.

## Projects and tasks

**Add a project** picks a folder. **New task** describes a change, and the agent starts on it. It uses your own models: one that opencode hosts is used only if you choose it.

- Each task works in its own copy of the repository (a git worktree), so your folder stays as it was and several tasks can run at once. It starts from the latest `main` on GitHub, whatever branch your folder is on. Work you haven't pushed isn't in it.
- The agent makes a branch when it starts to change something, and the task shows its name.
- The check button settles a task you're done with, and a merged pull request does too. Settled tasks are at the bottom of the sidebar. The arrow takes one up again, or just write to it. The bin next to the arrow deletes the conversation and the task's copy of the project, after asking. Its branch and its pull request stay, and you are told first if the copy has work that is nowhere else.
- In the sidebar, each task shows its pull request (green is open, gray a draft, purple merged or closed) and the logo of the model that answered last.
- Files that git ignores, such as `.env`, aren't in the copy. Settings can turn this off.
- **Build** writes code, **Plan** only reads it and proposes. Each has its own model, and the message box shows the one that is on. With hybrid mode, the frontier model plans until you choose another one there. If you turn hybrid mode on or off later, the tasks that are in Plan follow.
- While your GPU is off or starting, the box also says who answers for now.
- The model menu has Vramless's models first, then your own computer's, then each [AI account you connected](own-models.md) under its own name, then the ones opencode brings. From Amazon Bedrock it shows only the models in Vramless's catalog.
- Under the text box are the effort, with the levels that the chosen model has ("Fixed effort" when it has none), and the permissions. New tasks start with the effort you last chose on the New task page. The permissions are: ask for everything, ask before commands (the default), or full access.
- While the agent works, a line next to a small brain says what it is thinking, one sentence at a time.
- The box at the top right shows the task's branch, the branch's pull request, the changes and the subagents. Press one to open it: a subagent opens with what it was given, its commands and its answer, as it works. Under each subagent is the model it runs on. A task you started from an issue shows the issue too. **Ready** marks a draft as ready for review.
- The changes, the pull request and a terminal open next to the task. Drag the panel's left edge to make it wider, up to a third of the window; a double-click resets it. The terminal is in your project's folder, not in the task's copy. In the changes, press a line to write a comment on it for the agent.
- Type `@` to name a file. Paste or drop a picture, such as a screenshot: Qwen4 and Muse Glimmer read them, and so do some frontier models. The app says so when the model you chose can't.
- Type `#` to name a pull request, and pick it from the list: green is open, gray a draft, purple closed or merged. The agent gets its title, branch and address, and reads the rest with `gh`.
- Type `/` to ask for a skill (see below).
- Start a message with `! ` to run a command yourself, such as `! aws sso login`. It runs in the task's folder, on the computer that has the project, and shows what it says while it runs. The agent reads that with your next message. A command that asks for something while it runs needs the terminal. A Google account's task can't take commands.
- A message you send while the agent works is gray and dotted until the agent reads it, which is when its work is done. Press **Steer** under it to have the agent read it before its next step, or the cross to take it back. `Ctrl Enter` (`⌘Enter` on a Mac) sends and steers at once. A Google account's agent reads every message during its work.
- After an answer, the empty message box shows in gray what you might write next. Press `Tab` to write it, change it if you like, and send it. When the agent has a question, `Tab` writes the answer it recommends. The task's model is asked for this, so by default it only happens where that costs nothing more: on your GPU while it is on, on your own hardware, and with a Claude or ChatGPT plan, where it counts toward the plan's limits. Settings has **When free**, **Always** and **Never**.
- Select any part of an answer and press `Ctrl C` (`⌘C` on a Mac), or right-click it, to copy it. A right click on code copies all of it.
- **Undo** next to one of your messages takes the task and its files back to before it. What a command did outside the folder stays done.
- When the agent has a question, it stands above the message box with a button for each answer. Write in the message box to answer in your own words. **Skip** lets the agent go on without one. A Google account's agent asks in its answer.
- When a plan is ready, **Start building** hands it to Build.
- Under each answer is the model that gave it. The ring under the message box shows how full the model's context is; press it to shorten the conversation.

With GitHub connected you can start a task from an issue, open a pull request and merge it.

- **The checks** are in one box. An orange circle turns while one runs, next to how long it has been running. Press a check to open its log on GitHub.
- **Tick a checklist** in the description by pressing its boxes. GitHub has it a moment later.
- **Edit** changes the title and the description. If someone else changed them on GitHub meanwhile, nothing is overwritten and the app says so.
- **Copy the link** with the button next to the number.

## Have a pull request looked after

Open the **Pull request** panel of a task and turn on **Watch this pull request**. The app looks at it every minute, and gives the agent what there is to do:

- **Checks that failed**, with the end of their logs.
- **Conflicts** with the branch it goes into.
- **What reviewers write:** you, people who can change the repository, and review bots. Comments of strangers are left out.

The agent fixes it, commits and pushes. It goes on when you close the window, as long as the computer is on; the icon in the tray, or in a Mac's menu bar, says so and can turn it off. With **Ask before commands** the agent waits for your approval each time, so choose **Full access** if it should work alone.

**Merge when it's ready** is a second switch. The app then merges once every check passed, no review is missing and everything is pushed.

The app tells you when it needs you: after three tries at the same checks, or when the agent ended without a fix. Watching ends when the pull request is merged or closed, or the task is settled.

Each fix uses your model, and starts your GPU when the task's model runs there. The daily limit holds here too.

## Skills

A skill is a page of instructions, such as how your project writes release notes. The agent reads one when a task calls for it. To ask for one yourself, type `/` in a message.

**Skills** in the sidebar lists the ones you have. The skills you made for Claude Code, Codex or opencode are there already. **New skill** writes one, and **Add a folder** copies one you downloaded, or all those of a repository. Both go to `~/.agents/skills` and work in every project. A project's own skills are in its `.claude/skills`, `.opencode/skills` or `.agents/skills`.

One skill comes with Vramless: **delegate**. Start a message with `/delegate`, and the task's model plans the work, gives the pieces to helpers and reviews what they did. See [Let one model lead and another work](own-models.md#let-one-model-lead-and-another-work). If you already have a skill with that name, yours is used.

An agent follows what a skill says, so read one from the internet before you add it.

## Your project's instructions

An agent follows the `AGENTS.md` in the top folder of your project. Without one it follows `CLAUDE.md`, so a project you set up for Claude Code works as it is, with any model. The one in a subfolder counts when the agent works there, and `~/.claude/CLAUDE.md` in every project.

- **Files it imports** with `@docs/style.md` are read too, when they are inside the project. Files with secrets, such as `.env`, never are.
- **A file you didn't commit** isn't in the task's own copy of the project. The app gives the agent its text when a task starts.
- **With a Google account**, Antigravity has its own instruction files. The app gives it your `CLAUDE.md` when there is no `AGENTS.md`.

Subagents get the files that are committed, without what they import.

## Pictures, videos and pages in an answer

Ask an agent to show you something: a chart of your numbers, a diagram of the code, a screenshot, a page to try. The answer shows it. Click a picture to enlarge it, and press the folder to find the file.

- The agent makes these with code or with programs you have. Vramless has no model that makes photos or videos from a description.
- A page works in the answer, but it has no internet and can't reach the app.
- What isn't part of your project is kept in `~/.vramless/shown`. You can delete what is in there; the answers then say that the file isn't there.
- Only files in your project, in that folder and in the temporary folder are shown.

## Your plans

With a Claude plan, the card at the bottom left shows how much of the session and of the week is used, and the **Usage** page shows each window and when it resets. ChatGPT and GitHub Copilot don't tell Vramless, so the page links to their own.

When a plan reaches its limit in the middle of a task, the task says so above the message box. With OpenRouter connected you can go on at once with one of its models, choose another one, or wait. The app never switches by itself.

## Your GPU

The card at the bottom left shows whether your GPU is on, with **Start** and **Stop**, and what today cost. While it starts, a bar shows the step it is on: preparing AWS, copying the model (the first time only), waiting for a GPU, booting, downloading and loading the model. The GPU turns itself off after 15 minutes without a request, even if the app is closed or your computer is asleep. In its last minutes the card offers **Keep it on**.

AWS counts a GPU in your quota until it is really off. If your quota fits one, **Start** first waits for the last one.

**Start** and **Stop** are for the GPU alone. While it is off, your frontier model answers, billed by use, and your next message to the GPU's model starts the GPU again.

A GPU that you saved and never started has nothing in AWS yet. The message box then says that it isn't started, with **Start** and **Choose another model**, and sends nothing to it. In the list of models it is "Your GPU in AWS, not started": a model on your own hardware has its own line.

Closing the window ends the agents and the gateway they use. The GPU then turns itself off after its idle time: press **Stop** first if you're done for the day.

### Work without a GPU

Do you have hardware that runs your model now, or an AI account you prefer? In **Settings**, under **GPU**, press **Use no GPU**. Your GPU turns off, and your own hardware or your AI account answers your tasks. If you have neither yet, the app helps you connect one first.

- **Keep the setup in AWS** to go back at any time with **Use it again**. AWS bills the storage of the model's files meanwhile. This works without signing in to AWS.
- **Delete it from AWS** removes what Vramless made in your account. Turn on **Save my GPU settings** if you may want the same GPU again: the model, the region and the rest are then chosen already. Without it, you start from the beginning. Either way, **Set up a GPU** in the settings brings one back.

The stack's frontier models stop answering too. To keep only those, billed by use, press **Use only a frontier model in AWS** in the same dialog.

## Share a GPU with your team

A team is one big GPU in an AWS account that several people use. The app looks for one as soon as you sign in to AWS, so when you reach the GPU step it is there: which model it runs, where, whether it is on and who is connected.

To join, choose the context you reserve (512K leaves room for more teammates), the name your teammates see, and what the frontier model does for you: fallback, hybrid, both or neither. Then press **Join**. If the GPU is off, this starts it, and AWS bills it to the account.

- If you already have a GPU of your own, the team is in **Settings**, under **GPU**. Your own GPU then turns off, and **Use it** goes back to it.
- **Disconnect** on the card gives your place to your teammates. The GPU stays on for them, and turns itself off when nobody uses it. Closing the app does the same, and opening it connects you again if there is still room.
- No team yet? Choose a GPU of the **Team** row. Anyone in your AWS account can then join it.
- The model and the idle time are the team's: `vramless up --team-update` in a terminal changes them for everyone.

If your account already has a GPU that one person set up, the app asks if it is yours. Say it's a colleague's, and yours is set up next to it.

## Settings

| Part | What you can change |
|---|---|
| **GPU** | Your team, another GPU or model, when it turns itself off, working without one, and deleting everything from AWS |
| **Frontier model** | Which one, what it does and where it runs |
| **Spending** | A limit for each day: the app tells you, or also stops the GPU. It watches while it is open |
| **AI accounts** | [Claude, OpenAI, Google, GitHub Copilot, OpenRouter and others](own-models.md) |
| **Your own hardware** | The model server on your own computer |
| **Other computers** | [Work on another computer, or let yours use this one](other-computers.md) |
| **AWS** | The account or the profile |
| **Agents** | The model that [helpers](own-models.md#let-one-model-lead-and-another-work) run on, the permissions that new tasks start with, separate copies, and the disk space of settled tasks |
| **This app** | Notifications, when a task finishes or needs you and when your GPU is ready or about to turn off, the first setup again, and deleting everything |
| **Connected** | opencode, GitHub and git |
| **Your own editor** | The `vramless` command |

**Start over**, under **This app**, goes through the first setup's steps again. Nothing is deleted, and what you have already is shown as done.

**Delete everything**, below it, asks first. It deletes what Vramless made in your AWS account, with the model's files, and then your settings, your list of projects, your usage and the pairings with other computers. It takes a few minutes, and needs you to be signed in to AWS. If something can't be deleted from AWS, your settings stay, so that you can try again. A team's GPU stays if anyone else has joined the team. Your code, your conversations and the accounts you signed in to stay too: they aren't Vramless's.

## Use your own editor

The `vramless` command comes with the app and uses the same GPU and settings. In a project's folder:

```sh
vramless up
```

It opens opencode there. The gateway it starts goes on when you close the app, until `vramless down`. For another client, `vramless up --no-code` starts the gateway only: an OpenAI-compatible API on `127.0.0.1:4141`.

If you got the app from the disk image on macOS, install the command first: **Settings**, then **Your own editor**.

## Updates

When there is a new version, a row above the GPU card says so. If you installed the app from the disk image on macOS or the setup program on Windows, press it: the app downloads the new version, checks it and opens again. Otherwise it opens the download page, and you update the way you installed it.

## What it keeps, and where

- `~/.vramless`: the settings (`config.yaml`, and `app-stack` for the GPU the app is on), your usage, the tasks' copies (`worktrees`), and the opencode and `gh` that the app installed (`tools`).
- `~/.aws`: your AWS sign-in, where AWS's own tools keep it. It is temporary, and Vramless never sees your password.
- Your tasks' conversations are in opencode, on this computer. So are the sign-ins and keys of the AI accounts you connected. Claude Code and Antigravity keep their own sign-in, and the conversations of a Google account's tasks are in `~/.vramless/antigravity`.

The app runs a server that only this computer can reach, with a key that only its window has. It sends nothing about you anywhere. Twice a day at most, it asks GitHub whether there is a new version.

## When something is wrong

| What you see | What to do |
|---|---|
| "Your AWS sign-in has ended" | Press **Sign in**. AWS ends a sign-in after some hours. A task that waits for it goes on by itself |
| The company sign-in says no account | Ask whoever manages AWS for a role that may create resources |
| The GPU stays on "Starting" | AWS may have none to spare. The frontier model goes on answering; another region or GPU may have a better score |
| The app doesn't open | Its log is `~/.vramless/app.log` |

## For developers: a new opencode

The app was tested with the version in `internal/tools`. To move to another: change the version, take the sums from the release's `SHA256SUMS`, run `VRAMLESS_TOOLS_TEST=1 go test ./internal/tools` and `go test ./internal/app ./cmd/vramless`, then do a task in the app, with a command to approve and a file changed.
