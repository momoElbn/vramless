# Where a model works on a coding task: Go, bash and the usual Unix tools, as an
# ordinary user. It runs without a network. The build fills Go's cache with the
# standard library, so that a task's first test doesn't spend a minute on it.
FROM golang:1.27-bookworm@sha256:4fa7c968ba93f1635670522dbb01a2c78150443e1385746924566079f36570ea
# WORKDIR creates the folder as root, even after USER, so it is made here and
# given to the user the model works as.
RUN useradd --create-home dev && mkdir -p /home/dev/shop && chown dev:dev /home/dev/shop
USER dev
ENV GOTOOLCHAIN=local GOFLAGS=-mod=mod GOPROXY=off
WORKDIR /home/dev/shop
RUN go build std && go build -race std \
 && mkdir /tmp/warm && cd /tmp/warm && go mod init warm \
 && printf 'package warm\n\nimport (\n\t_ "bufio"\n\t_ "encoding/csv"\n\t_ "encoding/json"\n\t_ "flag"\n\t_ "net/http"\n\t_ "os/exec"\n\t"testing"\n)\n\nfunc TestWarm(*testing.T) {}\n' >warm_test.go \
 && go vet ./... && go test ./... && go test -race ./... && rm -r /tmp/warm
