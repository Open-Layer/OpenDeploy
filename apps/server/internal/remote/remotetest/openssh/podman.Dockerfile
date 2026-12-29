# A server with Podman, for the tests: Podman needs systemd to look at the health
# of its containers. Nothing of the machine where it runs is in it. The tests of
# internal and the ones of web/e2e start it, always on a disposable machine.
ARG BASE=debian:13
FROM ${BASE}
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates dbus-user-session libpam-systemd openssh-server procps systemd systemd-sysv \
  && apt-get install -y podman \
  && rm -rf /var/lib/apt/lists/* /etc/ssh/ssh_host_* \
  && useradd --create-home --uid 1000 --shell /bin/bash ana
# Docker takes a registry of its own server without TLS, and Podman when somebody
# says so.
COPY <<"REGISTRIES" /etc/containers/registries.conf.d/local.conf
[[registry]]
location = "localhost"
insecure = true
REGISTRIES
# Whoever starts it gives it the key that can enter, and says who has the engine:
# root, or a user of its own.
COPY <<"SETUP" /usr/local/bin/setup
#!/bin/sh
set -e
key="$1"
engine="$2"
enter() {
  mkdir -p -m 700 "$2/.ssh"
  echo "$key" > "$2/.ssh/authorized_keys"
  chmod 600 "$2/.ssh/authorized_keys"
  chown -R "$1:" "$2/.ssh"
}
wait_for() {
  tries=0
  until "$@" >/dev/null 2>&1; do
    tries=$((tries + 1))
    if [ $tries -gt 300 ]; then "$@"; exit 1; fi
    sleep 0.1
  done
}
wait_for systemctl is-active dbus
systemd-run --quiet --on-active=2h systemctl poweroff
ssh-keygen -A >/dev/null
# It could try to start before it had keys, and give up. Its folder goes away
# with it, and no server of SSH works without that folder.
systemctl reset-failed ssh
systemctl restart ssh
enter root /root
enter ana /home/ana
case "$engine" in
podman)
  systemctl enable --quiet --now podman.socket
  wait_for test -S /run/podman/podman.sock
  ;;
podman-rootless)
  loginctl enable-linger ana
  wait_for test -S /run/user/1000/bus
  su - ana -c 'export XDG_RUNTIME_DIR=/run/user/1000; systemctl --user enable --quiet --now podman.socket'
  wait_for test -S /run/user/1000/podman/podman.sock
  ;;
esac
SETUP
RUN chmod 755 /usr/local/bin/setup
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
