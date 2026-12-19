# sandboxd-upgrader — runs ./upgrade.sh on behalf of the control plane so an
# in-place upgrade can outlive the control-plane container it replaces.
# docker:cli already ships the compose plugin and git; upgrade.sh needs bash.
FROM docker:27-cli
ARG TARGETARCH
RUN apk add --no-cache bash curl coreutils \
 # The upgrader runs as root and mounts a checkout owned by whoever installed
 # sandboxd; without this git refuses with "dubious ownership". The container
 # is throwaway and only ever sees that one checkout, so trusting it is safe.
 && git config --system --add safe.directory '*' \
 # cosign verifies the signed release images, so "Upgrade now" pulls them
 # instead of building every image from source (minutes, not most of an hour
 # on a laptop). Same pinned version and checksums as the desktop engine setup.
 && case "${TARGETARCH:-$(uname -m)}" in \
      amd64|x86_64) arch=amd64; sum=bcfeae05557a9f313ee4392d2f335d0ff69ebbfd232019e3736fb04999fe1734 ;; \
      arm64|aarch64) arch=arm64; sum=2cbcea1873ad76274c3f241ef175d204654e3aac3e73e6ec4504e5227015cb0a ;; \
      *) echo "unsupported architecture" >&2; exit 1 ;; \
    esac \
 && curl -fsSL -o /usr/local/bin/cosign "https://github.com/sigstore/cosign/releases/download/v2.5.2/cosign-linux-${arch}" \
 && echo "${sum}  /usr/local/bin/cosign" | sha256sum -c - \
 && chmod 755 /usr/local/bin/cosign
ENTRYPOINT ["/bin/bash"]
