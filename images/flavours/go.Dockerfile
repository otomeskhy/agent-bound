FROM golang:1-trixie AS go

FROM agent-bound/base
USER root
# A C compiler for packages that use cgo, and for go test -race.
RUN apt-get update \
 && apt-get install -y --no-install-recommends gcc libc6-dev \
 && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
# Tools from go install land in the home volume; last, so they replace nothing.
ENV PATH=/usr/local/go/bin:$PATH:/home/agent/go/bin
USER agent
