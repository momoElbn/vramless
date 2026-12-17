package agent

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"

	"github.com/momoElbn/vramless/internal/auth"
)

// SSM is what the agent does with Parameter Store; *ssm.Client implements
// it.
type SSM interface {
	GetParameter(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
	PutParameter(context.Context, *ssm.PutParameterInput, ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
}

// AutoScaling is what the agent does with its group; *autoscaling.Client
// implements it.
type AutoScaling interface {
	SetDesiredCapacity(context.Context, *autoscaling.SetDesiredCapacityInput, ...func(*autoscaling.Options)) (*autoscaling.SetDesiredCapacityOutput, error)
}

// Timings of the agent. The idle timeout and max uptime come from the stack.
const (
	// bootTimeout turns off an instance whose vLLM never became ready. It
	// is generous: the first boot of a stack mirrors the weights.
	bootTimeout = time.Hour
	// scaleDownGrace is how long after setting its group to 0 the agent
	// expects to still be running.
	scaleDownGrace = 5 * time.Minute
	spotInterval   = 5 * time.Second
	healthInterval = 2 * time.Second
	healthTimeout  = 5 * time.Second
	tickInterval   = time.Second
	// shutdownGrace is how long requests in flight get to finish when the
	// instance shuts down.
	shutdownGrace = time.Minute
	awsTimeout    = 30 * time.Second
)

// imageReadyFile sits next to the weights-ready file. vramless-engine creates
// it once the vLLM image is pulled.
const imageReadyFile = "image-ready"

// Options is what New needs besides the Config.
type Options struct {
	Instance Instance
	IMDS     IMDS
	SSM      SSM
	ASG      AutoScaling
	Store    ObjectStore
	Logger   *slog.Logger

	// The rest have defaults; tests replace them.
	VLLMURL        string      // http://127.0.0.1:8000
	HubURL         string      // https://huggingface.co
	HasGPU         func() bool // whether the instance has an NVIDIA GPU
	Now            func() time.Time
	SpotInterval   time.Duration
	HealthInterval time.Duration
	TickInterval   time.Duration
}

// Agent runs on the GPU instance. Make one with New and call Run once.
type Agent struct {
	cfg      Config
	instance Instance
	imds     IMDS
	ssm      SSM
	asg      AutoScaling
	logger   *slog.Logger
	now      func() time.Time

	vllmURL   string
	transport *http.Transport
	mirror    *mirror
	copy      *localCopy
	hasGPU    func() bool

	spotInterval   time.Duration
	healthInterval time.Duration
	tickInterval   time.Duration

	life    *lifecycle
	metrics *metrics

	mu                             sync.Mutex // guards the boot times
	agentAt, image, weights, ready time.Time
}

// New returns an Agent.
func New(cfg Config, o Options) (*Agent, error) {
	if o.IMDS == nil || o.SSM == nil || o.ASG == nil || o.Store == nil || o.Logger == nil {
		return nil, errors.New("agent: a dependency is missing")
	}
	if o.VLLMURL == "" {
		o.VLLMURL = "http://127.0.0.1:8000"
	}
	if o.HubURL == "" {
		o.HubURL = "https://huggingface.co"
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.HasGPU == nil {
		o.HasGPU = hasNVIDIA
	}
	for _, d := range []struct {
		value *time.Duration
		def   time.Duration
	}{{&o.SpotInterval, spotInterval}, {&o.HealthInterval, healthInterval}, {&o.TickInterval, tickInterval}} {
		if *d.value <= 0 {
			*d.value = d.def
		}
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("agent: http.DefaultTransport is not an *http.Transport")
	}
	transport = transport.Clone()
	transport.Proxy = nil // vLLM is on this machine
	transport.DisableCompression = true

	start := o.Now()
	a := &Agent{
		cfg:            cfg,
		instance:       o.Instance,
		imds:           o.IMDS,
		ssm:            o.SSM,
		asg:            o.ASG,
		logger:         o.Logger,
		now:            o.Now,
		vllmURL:        o.VLLMURL,
		transport:      transport,
		mirror:         newMirror(cfg, o.Store, o.HubURL, o.Logger),
		copy:           newLocalCopy(cfg, o.Store, o.Logger),
		hasGPU:         o.HasGPU,
		spotInterval:   o.SpotInterval,
		healthInterval: o.HealthInterval,
		tickInterval:   o.TickInterval,
		agentAt:        start,
		life: &lifecycle{
			now:         o.Now,
			launch:      o.Instance.LaunchTime,
			start:       start,
			idleTimeout: cfg.IdleTimeout,
			maxUptime:   cfg.MaxUptime,
			bootTimeout: bootTimeout,
			grace:       scaleDownGrace,
		},
	}
	a.metrics = newMetrics(a)
	return a, nil
}

// Run serves the agent's API on ln over TLS and does the agent's other jobs
// until ctx ends. Requests in flight then get a minute to finish.
func (a *Agent) Run(ctx context.Context, ln net.Listener) error {
	defer ln.Close()
	// Only now can requests be checked: without the key nothing is served.
	clientAuth, err := a.readKey(ctx)
	if err != nil {
		return err
	}
	cert, sum, err := newCertificate(a.now())
	if err != nil {
		return err
	}
	if err := a.publishCert(ctx, sum); err != nil {
		return err
	}
	vllm, err := url.Parse(a.vllmURL)
	if err != nil {
		return fmt.Errorf("vLLM URL: %w", err)
	}
	srv := &http.Server{
		Handler:           a.handler(clientAuth, vllm),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}},
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// Refused handshakes, such as a gateway pinning an old
		// certificate, are of little interest.
		ErrorLog: slog.NewLogLogger(a.logger.Handler(), slog.LevelDebug),
		// No read or write timeout: a long prompt takes a while to send,
		// and answers stream for as long as the model writes.
	}

	jobs, stopJobs := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		stopJobs()
		wg.Wait()
		a.transport.CloseIdleConnections()
	}()
	for _, job := range []func(context.Context){a.watchSpot, a.watchVLLM, a.watchIdle, a.mirrorWeights} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job(jobs)
		}()
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ServeTLS(ln, "", "") }()
	a.logger.Info("agent serving",
		slog.String("address", ln.Addr().String()),
		slog.String("instance", a.instance.ID),
		slog.String("group", a.instance.ASG),
		slog.String("model", a.cfg.Model))
	select {
	case err := <-errc:
		return fmt.Errorf("agent: %w", err)
	case <-ctx.Done():
	}
	a.logger.Info("agent stopping")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close() // cut the answers still streaming
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("agent: %w", err)
	}
	return nil
}

// readKey reads the stack's API key from Parameter Store.
func (a *Agent) readKey(ctx context.Context) (*auth.Solo, error) {
	ctx, cancel := context.WithTimeout(ctx, awsTimeout)
	defer cancel()
	out, err := a.ssm.GetParameter(ctx, &ssm.GetParameterInput{
		Name:           aws.String(a.cfg.APIKeyParam),
		WithDecryption: aws.Bool(true),
	})
	if err != nil {
		return nil, fmt.Errorf("read the API key from %s: %w", a.cfg.APIKeyParam, err)
	}
	var key string
	if out.Parameter != nil {
		key = aws.ToString(out.Parameter.Value)
	}
	clientAuth, err := auth.NewSolo(key)
	if err != nil {
		return nil, fmt.Errorf("%s is empty: %w", a.cfg.APIKeyParam, err)
	}
	return clientAuth, nil
}

// publishCert writes the certificate's hash where the gateway reads it. The
// parameter and its tags already exist: Terraform made them.
func (a *Agent) publishCert(ctx context.Context, sum string) error {
	ctx, cancel := context.WithTimeout(ctx, awsTimeout)
	defer cancel()
	_, err := a.ssm.PutParameter(ctx, &ssm.PutParameterInput{
		Name:      aws.String(a.cfg.CertParam),
		Value:     aws.String(sum),
		Type:      ssmtypes.ParameterTypeString,
		Overwrite: aws.Bool(true),
	})
	if err != nil {
		return fmt.Errorf("publish the certificate's hash to %s: %w", a.cfg.CertParam, err)
	}
	return nil
}

// watchVLLM keeps the state in step with vLLM's /health.
func (a *Agent) watchVLLM(ctx context.Context) {
	every(ctx, a.healthInterval, func() bool {
		a.noteImage()
		check, cancel := context.WithTimeout(ctx, healthTimeout)
		defer cancel()
		body, err := a.getVLLM(check, "/health")
		if err == nil {
			err = loaded(body)
			_ = body.Close()
		}
		if ctx.Err() != nil {
			return true
		}
		if a.life.setHealth(err == nil) {
			a.mu.Lock()
			a.ready = a.now()
			a.mu.Unlock()
			a.logger.Info("vLLM is ready")
		}
		return false
	})
}

// loaded reads a /health answer: Strata's says whether the model is loaded,
// vLLM's (empty) and llama.cpp's say nothing more than its 200.
func loaded(body io.Reader) error {
	var h struct {
		Loaded *bool `json:"loaded"`
	}
	data, err := io.ReadAll(io.LimitReader(body, 64<<10))
	if err != nil {
		return err
	}
	if json.Unmarshal(data, &h) == nil && h.Loaded != nil && !*h.Loaded {
		return errors.New("the engine's model isn't loaded")
	}
	return nil
}

// watchIdle turns the instance off when its time has come.
func (a *Agent) watchIdle(ctx context.Context) {
	every(ctx, a.tickInterval, func() bool {
		a.scaleDownIfDue(ctx)
		return false
	})
}

// scaleDownIfDue sets the group to 0 when the idle timeout, the max uptime
// or the boot timeout has passed. A failed call is tried again next time.
func (a *Agent) scaleDownIfDue(ctx context.Context) {
	reason, ok := a.life.claimScaleDown()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, awsTimeout)
	defer cancel()
	_, err := a.asg.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(a.instance.ASG),
		DesiredCapacity:      aws.Int32(0),
		HonorCooldown:        aws.Bool(false),
	})
	if err != nil {
		a.life.releaseClaim()
		a.logger.Error("turn the instance off", slog.String("reason", reason), slog.String("error", err.Error()))
		return
	}
	a.logger.Info("turning the instance off", slog.String("reason", reason), slog.String("group", a.instance.ASG))
}

// mirrorWeights puts the model in the bucket if it isn't there, copies it to
// the instance's disk for an engine that reads local files, then lets the
// engine start. It retries until it works; a mirror that never does is ended
// by the boot timeout.
func (a *Agent) mirrorWeights(ctx context.Context) {
	wait := 5 * time.Second
	for {
		err := a.mirror.run(ctx)
		if err == nil && a.cfg.ModelDir != "" {
			// The CPU instance that only mirrors the weights has no use
			// for them on its disk.
			if a.hasGPU() {
				err = a.copy.run(ctx, a.mirror.files)
			} else {
				a.logger.Info("no GPU: the model isn't copied to this instance's disk")
			}
		}
		if err == nil {
			err = a.signalWeights()
		}
		if err == nil || ctx.Err() != nil {
			return
		}
		a.logger.Error("mirror the weights", slog.String("error", err.Error()), slog.Duration("retry_in", wait))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, 2*time.Minute)
	}
}

// hasNVIDIA reports whether a PCI device of the instance is NVIDIA's, as
// vramless-engine checks too.
func hasNVIDIA() bool {
	vendors, _ := filepath.Glob("/sys/bus/pci/devices/*/vendor")
	for _, v := range vendors {
		if b, err := os.ReadFile(v); err == nil && strings.TrimSpace(string(b)) == "0x10de" {
			return true
		}
	}
	return false
}

// signalWeights creates the file vramless-engine waits for. After a restart of
// the agent it exists already, and its time is when the weights were ready.
func (a *Agent) signalWeights() error {
	at, ok := modTime(a.cfg.WeightsReady)
	if !ok {
		if err := os.MkdirAll(filepath.Dir(a.cfg.WeightsReady), 0o755); err != nil { //nolint:gosec // G301: an empty marker in /run
			return fmt.Errorf("signal that the weights are ready: %w", err)
		}
		if err := os.WriteFile(a.cfg.WeightsReady, nil, 0o644); err != nil { //nolint:gosec // G306: an empty marker
			return fmt.Errorf("signal that the weights are ready: %w", err)
		}
		at = a.now()
	}
	a.mu.Lock()
	a.weights = at
	a.mu.Unlock()
	return nil
}

// noteImage records when the engine image was pulled, once vramless-engine has
// said so.
func (a *Agent) noteImage() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.image.IsZero() {
		a.image, _ = modTime(filepath.Join(filepath.Dir(a.cfg.WeightsReady), imageReadyFile))
	}
}

// The files vramless-engine.service's ExecStopPost writes next to the
// weights-ready file after a failed exit: one line "<unix time> <status>"
// each, and the engine's last log lines.
const (
	engineExitsFile = "engine-exits"
	engineLastFile  = "engine-last"
	// maxLastBytes keeps /healthz small: the end of the engine's last words.
	maxLastBytes = 800
)

// engineExits reads what the engine's unit recorded; nil when the engine
// hasn't failed.
func (a *Agent) engineExits() *EngineExits {
	dir := filepath.Dir(a.cfg.WeightsReady)
	data, err := os.ReadFile(filepath.Join(dir, engineExitsFile))
	if err != nil {
		return nil
	}
	var count int
	status := ""
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		count++
		if len(f) > 1 {
			status = strings.Join(f[1:], " ")
		}
	}
	if count == 0 {
		return nil
	}
	last, _ := os.ReadFile(filepath.Join(dir, engineLastFile))
	text := strings.TrimSpace(string(last))
	if len(text) > maxLastBytes {
		text = "…" + text[len(text)-maxLastBytes:]
	}
	return &EngineExits{Count: count, Status: status, Last: text}
}

func modTime(path string) (time.Time, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

func (a *Agent) bootTimes() Boot {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		t = t.UTC()
		return &t
	}
	return Boot{
		Launch:  at(a.instance.LaunchTime),
		Agent:   at(a.agentAt),
		Image:   at(a.image),
		Weights: at(a.weights),
		Ready:   at(a.ready),
	}
}
