// Command preview draws the compact view of `vramless up` with made-up
// steps, so that its look can be seen without AWS: go run ./internal/ui/preview
//
// Nothing here talks to AWS, and the sizes and times are made up.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/momoElbn/vramless/internal/ui"
)

func main() {
	u := ui.New(os.Stdout, ui.Detect(os.Stdout, os.Getenv))
	if !u.Pretty() {
		fmt.Fprintln(os.Stderr, "preview: run it in a UTF-8 terminal to see the compact view; this is the plain one")
	}
	run(u, func(n int) { time.Sleep(time.Duration(n) * time.Second) }, 80*time.Millisecond)
}

// run draws the steps; pause waits a number of seconds, and tick is the time
// between two redraws of the bar.
func run(u *ui.UI, pause func(int), tick time.Duration) {
	u.Headline("preview")
	u.Cards(
		ui.Card{Title: "Model", Lines: []string{"qwen4-35b-budget", "1M context · 4-bit IQ4_XS", "Strata"}},
		ui.Card{Title: "Plan agent", Lines: []string{"Amazon Ergo 1.0", "$1.1 / $3.3 per 1M tokens", "Bedrock · US"}},
		ui.Card{Title: "Fallback", Lines: []string{"Kimi K3.1", "$4.4 / $22 per 1M tokens", "Bedrock · US"}},
	)
	u.Linef("")

	step := u.Step("Checking your account")
	pause(1)
	step.Done("Account ready")

	step = u.Step("Creating the AWS setup")
	step.Detail("a few minutes")
	pause(3)
	step.Done("AWS setup ready")

	u.Step("Connecting opencode").Done("opencode connected")
	step = u.Step("Starting the gateway")
	pause(1)
	step.Done("Gateway on 127.0.0.1:4141")

	step = u.Step("Starting the instance")
	pause(1)
	step.Detail("Spot $0.37–$2.20/h")
	pause(2)
	step.Done("Instance started  " + u.Dim("Spot $0.37–$2.20/h"))

	step = u.Step("Getting the model ready")
	step.Detail("fetching the weights and the vLLM image")
	pause(1)
	const total = 3 << 30
	for done := int64(0); done <= total; done += total / 60 {
		step.Progress("copying the weights", done, total)
		time.Sleep(tick)
	}
	step.Detail("pulling the vLLM image")
	pause(2)
	step.Detail("loading the model")
	pause(2)
	step.Done("Model ready")

	u.Linef("")
	u.Notef("Opening opencode… (not in the preview)")
	u.Linef("")
}
