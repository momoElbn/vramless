# The models you already have

The [desktop app](desktop.md) doesn't need a GPU in AWS. It can use the AI accounts you pay for, and a model server on your own computer. Choose either on the welcome screen, or add them later in the settings. If you have a GPU in AWS and want to stop using it, see [Work without a GPU](desktop.md#work-without-a-gpu).

## Connect an AI account

Open **Settings**, find **AI accounts** and press **Connect**.

| Account | With your plan | With an API key |
|---|---|---|
| **Claude** | Yes, through [Claude Code](https://claude.com/product/claude-code). The app installs it if you don't have it, and you sign in on Anthropic's page | Yes |
| **OpenAI** | Yes, a ChatGPT plan | Yes |
| **Google** | Yes, through [Antigravity](https://antigravity.google). The app installs it if you don't have it, and you sign in on Google's page | Yes |
| **GitHub Copilot** | Yes, with a code that you enter at GitHub | No |
| **OpenRouter** | No | Yes. See [OpenRouter](#openrouter) |
| **xAI, Mistral, DeepSeek** | No | Yes, under **Another service** |

Each account then has a heading of its own in the model menu. It shows the newest models first, and **Show all** has the rest.

- **Where your code goes.** To the company behind the account, not to your AWS account. The menu says so. These models don't stay in Canada, whatever your GPU's setting is.
- **What it costs.** A plan's own limits apply, and an API key is billed by the company. The app's daily limit only counts AWS.
- **When it is used.** When you choose it. The app only starts with an account's model if you have no other.
- **Where the sign-in is.** opencode keeps it on this computer. Claude Code keeps Claude's, and Antigravity your Google account's. Vramless passes a pasted key on once and doesn't write it anywhere. An account you connected in opencode before is there already.

**Disconnect** makes opencode forget the account. Claude Code and Antigravity themselves stay signed in.

Claude works here with opencode's tools and permissions. It follows your project's [instructions](desktop.md#your-projects-instructions) and your skills, but not Claude Code's hooks, MCP servers or memory.

### OpenRouter

One key from [OpenRouter](https://openrouter.ai/settings/keys) gives your tasks models of many companies, and you pay OpenRouter for what you use. Set a spending limit on the key there.

The menu shows a few models first, with what a million tokens cost in and out, and **Show all** has the rest. Vramless sends every request with zero data retention and no data collection, so only providers that keep nothing and don't train on it answer. A model that none of them takes isn't listed.

opencode keeps the key. Its requests pass through the app on your computer, which adds those two rules and passes each one on. It keeps neither the key nor what was sent. So OpenRouter works in the app; opencode in a terminal uses its own settings.

It is also what a task can go on with when [a plan reaches its limit](desktop.md#your-plans).

### With a Google account

Antigravity is Google's own agent, and Google allows its plans only there. So Antigravity runs these tasks, not opencode. They look like your other tasks, with a few differences:

- **What Google does with your code.** [Google's terms](https://antigravity.google/terms) let it use what you send to improve its products, and people there may read it. For code that must stay private, use another model.
- **A task stays where it began.** To go from a Google account's model to another one, or back, start a new task.
- **Always allow** is for that command in that task only. What you allowed in Antigravity's own settings isn't asked here either.
- There is no undo and no **Compact** in these tasks, and they don't use **Helpers**.
- When your plan's limit is reached, the task says so. Vramless doesn't show how much is left.

Your sign-in happens on the computer that runs the app. With [another computer](other-computers.md), that is the host.

## Use your own hardware

Start your model server, and choose **Your own hardware** in the setup. The app finds the server and uses it, with the model and the context it runs with. There is nothing to fill in. Later, open **Settings**, find **Your own hardware** and press **Find it**.

- **Any server with the OpenAI API works,** on any port: llama.cpp, Strata, Basalt, Radiance, vLLM, SGLang, LM Studio, Ollama and others.
- **Several servers?** The app lists them, and you choose one.
- **A server on another computer of yours?** [Pair the two](other-computers.md#use-only-its-model), and the app finds it there too. Your projects stay on this one.
- **A server without Vramless next to it?** Give its address, such as `192.168.1.20:8000`.
- **Another model or context?** Start your server again with it. The app notices when you come back to its window.

A few servers don't say their context, and Ollama only does once the model is loaded. The app then takes 32K. If yours is different, press **Change** and set it: with a larger one here than on the server, long tasks fail.

Vramless doesn't start, stop or install the server, and a server that asks for a key isn't supported yet.

## Let one model lead and another work

In **Settings**, under **Agents**, choose a model for **Helpers**. The model of your task can then hand well-defined work to it, and check what comes back. For example, Claude leads, and a model on your own graphics card does the edits.

The task's model decides when to use a helper. To be sure, start your message with `/delegate`:

```
/delegate Add a dark theme to the settings page
```

The task's model then plans the work and splits it, the helpers write the code, and the task's model reads what they changed, runs the checks and sends back what is wrong. If you haven't chosen a model for Helpers yet, the app asks for it.

The box at the top right of the task shows each helper and its model. Press one to see its work.
