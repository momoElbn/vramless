// Command vramless-agent runs on the GPU instance next to vLLM (see
// internal/agent). systemd starts it without arguments, with its
// configuration in the environment; `vramless-agent version` prints the
// version.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/ec2/imds"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/telemetry"
	"github.com/momoElbn/vramless/internal/version"
)

// listenAddr is the one port the security group lets in.
const listenAddr = ":443"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "vramless-agent:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	switch {
	case len(args) == 1 && args[0] == "version":
		_, err := fmt.Fprintln(stdout, "vramless-agent", version.Get())
		return err
	case len(args) > 0:
		return fmt.Errorf("unknown arguments %q: run it without any, or with \"version\"", args)
	}
	return serve(ctx, getenv, stderr)
}

// serve runs the agent until ctx ends.
func serve(ctx context.Context, getenv func(string) string, stderr io.Writer) error {
	cfg, err := agent.ConfigFromEnv(getenv)
	if err != nil {
		return err
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(cfg.Region))
	if err != nil {
		return fmt.Errorf("AWS configuration: %w", err)
	}
	md := imds.NewFromConfig(awsCfg)
	instance, err := agent.Identify(ctx, md)
	if err != nil {
		return err
	}

	// The log goes to the journal and to the stack's log group.
	shipper := agent.NewLogShipper(cloudwatchlogs.NewFromConfig(awsCfg), cfg.LogGroup, "agent/"+instance.ID, stderr)
	logger := telemetry.NewLogger(io.MultiWriter(stderr, shipper), slog.LevelInfo)
	shipCtx, stopShipping := context.WithCancel(context.WithoutCancel(ctx))
	shipped := make(chan struct{})
	go func() {
		defer close(shipped)
		shipper.Run(shipCtx)
	}()
	defer func() {
		stopShipping()
		<-shipped
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shipper.Flush(ctx); err != nil {
			_, _ = fmt.Fprintln(stderr, "vramless-agent: ship logs:", err)
		}
	}()

	a, err := agent.New(cfg, agent.Options{
		Instance: instance,
		IMDS:     md,
		SSM:      ssm.NewFromConfig(awsCfg),
		ASG:      autoscaling.NewFromConfig(awsCfg),
		Store:    s3.NewFromConfig(awsCfg),
		Logger:   logger,
	})
	if err != nil {
		return err
	}
	logger.Info("agent starting", slog.String("version", version.Get().String()), slog.String("stack", cfg.Stack))
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", listenAddr)
	if err == nil {
		err = a.Run(ctx, ln)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("agent stopped", slog.String("error", err.Error()))
		return err
	}
	return nil
}
