#!/bin/sh
# Tests install.sh on servers that it starts and deletes: one of Debian and one of
# Ubuntu that get Docker, and one that gets Podman. The panel of each one also
# installs an engine on another server, through SSH. Each server is a container with
# its own systemd, so it needs privileges: run it only on a disposable machine or on
# a CI runner.
#
#   deploy/test-install.sh IMAGE VERSION NEXT [debian|ubuntu|podman]...
#
# IMAGE is the one of the panel in that Docker, as "make image" builds it, with two
# versions: the panel starts with the first one, and its button puts the other one
# in its place. The Docker is the one of DOCKER_HOST. "make install-test" does it
# all.

set -eu

here=$(cd "$(dirname "$0")" && pwd)
panel=$1 version=$2 next=$3 broken=99.0.0
shift 3
[ $# -gt 0 ] || set -- debian ubuntu podman
run=opendeploy-test-install-$$
work=$(mktemp -d)

cleanup() {
  docker ps --all --quiet --filter "label=io.opendeploy.run=$run" | xargs docker rm --force --volumes >/dev/null 2>&1 || true
  docker network rm "$run" >/dev/null 2>&1 || true
  for tag in latest "$next" "$broken"; do docker image rm "localhost:$port/opendeploy:$tag" >/dev/null 2>&1 || true; done
  rm -rf "$work"
}
port=0
trap cleanup EXIT
trap 'exit 1' INT TERM

# fail says how the server is too, because nobody can look at it later. Its data is
# only the one of this test.
fail() {
  {
    set +e
    echo "FAIL $server: $1"
    docker inspect --format 'server: {{.State.Status}}, exit {{.State.ExitCode}}, restarts {{.RestartCount}}, {{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$run-$server"
    docker exec "$run-client" curl -sk --max-time 20 --output /dev/null --write-out 'panel: HTTP %{http_code}, %{errormsg}\n' "https://$run-$server:9800/api/v1/status"
    docker exec "$run-$server-other" sh -c 'cat /etc/os-release | head -n 2; journalctl --no-pager --lines 40' 2>/dev/null
    docker exec "$run-$server" sh -c 'uptime; ip -brief address; ss -ltn; systemctl --failed --no-legend; for engine in docker podman; do command -v $engine >/dev/null && $engine ps --all && $engine logs --tail 30 "$($engine ps --all --quiet --filter name=opendeploy | head -n 1)"; done; journalctl --no-pager --lines 60'
  } 2>&1 | sed "s/^/$server| /" >&2
  exit 1
}

# on runs a command in the server of this test, and leaves what it says in "out".
on() { docker exec "$run-$server" sh -c "$1" >"$out" 2>&1; }
must() { on "$1" || { cat "$out" >&2; fail "$1"; }; }
# other runs one in the server where the panel installs an engine.
other() { docker exec "$run-$server-other" sh -c "$1" >"$out" 2>&1 || { cat "$out" >&2; fail "in the other server: $1"; }; }
must_not() { if on "$1"; then cat "$out" >&2; fail "it worked, and it should not: $1"; fi; }
says() { grep -q -- "$1" "$out" || { cat "$out" >&2; fail "it does not say: $1"; }; }

# outside asks the panel from another machine of the network, as the Internet does.
outside() { docker exec "$run-client" curl -fsk --max-time 20 "$@"; }
status() { outside "https://$run-$server:${1:-9700}/api/v1/status"; }

# api asks the panel as its administrator, from the pages of the panel.
api() {
  method=$1 path=$2
  shift 2
  outside --fail-with-body -b "/tmp/$server" -H "OpenDeploy-Session-Key: $key" -H 'Content-Type: application/json' -H "Origin: https://$run-$server:9800" \
    -X "$method" "$@" "https://$run-$server:9800/api/v1$path" >"$out" 2>&1
}

# until_panel waits until what the panel says of its version has a text.
until_panel() {
  tries=0
  until api GET /panel/version && grep -q -- "$1" "$out"; do
    tries=$((tries + 1))
    [ "$tries" -lt 150 ] || { cat "$out" >&2; fail "the panel never says: $1"; }
    sleep 1
  done
}

# update asks for another version, as the button does.
update() { api POST /panel/update -d "{\"version\": \"$1\", \"language\": \"es\"}" || { cat "$out" >&2; fail "the panel does not update to $1"; }; }

# broken_recipe is a version that changes the database, as a new one does, and then
# does not start.
broken_recipe() {
  cat <<RECIPE
FROM alpine:3.23
COPY --from=$panel:$next /install.sh /install.sh
LABEL org.opencontainers.image.version="$broken"
USER 10001:10001
ENV OPENDEPLOY_DATA_DIR=/data
HEALTHCHECK --interval=30s --start-period=15s CMD false
ENTRYPOINT ["/bin/sh", "-c", "cd /data && [ -e broken ] || { mkdir -p backups && cp opendeploy.db backups/opendeploy-\$(date -u +%Y%m%dT%H%M%S.000Z)-before-9999.db; rm -f opendeploy.db-*; echo broken | tee broken > opendeploy.db; }; echo I do not start; exit 1", "sh"]
RECIPE
}

# recipe is a server without an engine. $2 are more packages.
recipe() {
  case "$1" in
  almalinux*) install="dnf install -y ca-certificates dbus-daemon iproute procps-ng systemd $2 && dnf clean all" ;;
  *) install="apt-get update && apt-get install -y --no-install-recommends ca-certificates curl dbus iproute2 openssl procps systemd systemd-sysv $2 && rm -rf /var/lib/apt/lists/*" ;;
  esac
  cat <<RECIPE
FROM $1
RUN $install
RUN mkdir -p /etc/docker /etc/containers/registries.conf.d \
  && echo '{"insecure-registries": ["registry.test:5000"]}' > /etc/docker/daemon.json \
  && printf '[[registry]]\nlocation = "registry.test:5000"\ninsecure = true\n' > /etc/containers/registries.conf.d/test.conf
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
RECIPE
}

# start_machine starts a server with a name, from an image and more packages.
start_machine() {
  recipe "$2" "$3" | docker build --quiet --label io.opendeploy.test=1 --tag "opendeploy-test-server:$1" - >/dev/null
  # As a machine does, it starts again when its own system restarts.
  docker run --detach --restart on-failure:1 --privileged --cgroupns private --name "$run-$1" --hostname "$1" --network "$run" \
    --label io.opendeploy.test=1 --label "io.opendeploy.run=$run" \
    --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
    --volume /var/lib/docker --volume /var/lib/containerd --volume /var/lib/containers \
    "opendeploy-test-server:$1" >/dev/null
  tries=0
  # Some systems only start the service when something uses it.
  until docker exec "$run-$1" systemctl is-active dbus.socket >/dev/null 2>&1; do
    tries=$((tries + 1))
    [ "$tries" -lt 100 ] || fail "$1 does not start"
    sleep 0.2
  done
}

start_server() {
  case "$server" in
  debian | podman) start_machine "$server" debian:13 '' ;;
  ubuntu) start_machine "$server" ubuntu:24.04 '' ;;
  *) fail "there is no such server" ;;
  esac
  # If nobody deletes it, it ends by itself.
  must 'systemd-run --quiet --on-active=1h systemctl poweroff'
  # Podman waits for the network, and nothing in this server says that it is there.
  must 'systemctl start network-online.target'
  docker cp --quiet "$here/install.sh" "$run-$server:/root/install.sh"
}

# until_other waits until what the panel says of the other server has a text.
until_other() {
  tries=0
  until api GET "/servers/$id" && grep -q -- "$1" "$out"; do
    tries=$((tries + 1))
    [ "$tries" -lt 400 ] || { cat "$out" >&2; fail "the panel never says of the other server: $1"; }
    sleep 1
  done
}

# install_there asks the panel for an engine on the other server.
install_there() { api POST "/servers/$id/engine" -d "{\"engine\": \"$1\", \"language\": \"es\"}" || { cat "$out" >&2; fail "the panel does not install $1"; }; }

# test_engine installs an engine on another server, from the panel of this one.
test_engine() {
  user=ana
  case "$server" in
  debian) wanted=podman && start_machine "$server-other" debian:12 'openssh-server sudo' ;;
  ubuntu) wanted=docker && start_machine "$server-other" ubuntu:22.04 'openssh-server sudo' ;;
  podman) wanted=podman user=root && start_machine "$server-other" almalinux:9 'openssh-server sudo' ;;
  esac
  other 'systemd-run --quiet --on-active=1h systemctl poweroff'
  other 'systemctl start network-online.target; ssh-keygen -A; systemctl restart ssh 2>/dev/null || systemctl restart sshd'
  # Its sudo asks for a password, which nobody gives to the panel.
  [ "$user" = root ] || other "useradd --create-home --shell /bin/bash $user && echo '$user ALL=(ALL) ALL' >/etc/sudoers.d/$user"
  api GET /servers/key || fail "the panel has no key"
  line=$(sed -n 's/.*"publicKey":"\([^"]*\)".*/\1/p' "$out")
  other "home=\$(getent passwd $user | cut -d : -f 6) && mkdir -p -m 700 \$home/.ssh && echo '$line' >\$home/.ssh/authorized_keys && chmod 600 \$home/.ssh/authorized_keys && chown -R $user \$home/.ssh"
  address=$(docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$run-$server-other")
  api POST /servers -d "{\"name\": \"Other\", \"address\": \"$address\", \"port\": 22, \"username\": \"$user\"}" || { cat "$out" >&2; fail "the panel does not enter the other server"; }
  says '"engineState":"missing"'
  id=$(sed -n 's/^{"id":\([0-9]*\).*/\1/p' "$out")
  if [ "$server" = ubuntu ]; then
    # The Podman of this system is too old.
    says '"installable":\["docker"\]'
    if api POST "/servers/$id/engine" -d '{"engine": "podman"}'; then fail "the panel installs an old Podman"; fi
    says 'server.no_package'
  else
    says '"installable":\["docker","podman"\]'
  fi
  if [ "$user" != root ]; then
    install_there "$wanted"
    until_other '"problem":"needs_root"'
    other "echo '$user ALL=(ALL) NOPASSWD: ALL' >/etc/sudoers.d/$user"
  fi
  # A cluster stays as it is.
  other 'mkdir -p /etc/kubernetes/manifests'
  install_there "$wanted"
  until_other '"problem":"failed"'
  says 'podría romper el clúster'
  other 'rm -r /etc/kubernetes && ! command -v docker && ! command -v podman'
  # It waits while the server updates itself.
  waits=no
  if [ "$user" != root ]; then
    waits=yes
    other "echo 'use Fcntl; open my \$f, q(>), q(/var/lib/apt/lists/lock) or die; my \$lock = pack(q(s s x4 q q i x4), F_WRLCK, 0, 0, 0, 0); fcntl(\$f, F_SETLK, \$lock) or die; sleep 20;' >/root/lock.pl"
    other 'systemd-run --quiet --unit apt-lock perl /root/lock.pl && sleep 1 && systemctl is-active apt-lock'
  fi
  install_there "$wanted"
  [ "$waits" = no ] || until_other 'Espero a que termine'
  if [ "$server" = ubuntu ]; then
    # What started there goes on without the connection of the panel, and also lets
    # its user in. The panel enters again to have the group.
    other "pkill -KILL -u $user sshd"
    until_other '"problem":"lost"'
  fi
  until_other "\"engine\":\"$wanted\".*\"engineState\":\"ready\""
  says '"installation":null'
  [ "$user" = root ] && root=false || root=true
  [ "$wanted" = docker ] && root=false
  says "\"rootless\":$root"
  # The panel works with it.
  api GET "/servers/$id/containers" || { cat "$out" >&2; fail "the panel does not use the new engine"; }
  if api POST "/servers/$id/engine" -d "{\"engine\": \"$wanted\"}"; then fail "the panel installs an engine twice"; fi
  says 'server.has_engine'
}

test_server() {
  server=$1
  out=$work/$server.out
  start_server
  install='sh /root/install.sh --image registry.test:5000/opendeploy'

  # What it refuses, without changing anything.
  must_not 'setpriv --reuid=1000 --clear-groups sh /root/install.sh < /root/install.sh'
  says 'can.t open\|Permission denied\|needs root'
  must_not "$install --port 0"
  must_not "$install --wrong"
  says 'does not exist'
  must 'systemd-run --quiet --unit=other systemd-socket-activate --listen=9700 cat && sleep 1'
  must_not "$install"
  says 'uses the port 9700'
  must 'systemctl stop other'
  must 'mkdir -p /etc/kubernetes/manifests'
  must_not "$install"
  says 'could break the cluster'
  must 'rm -r /etc/kubernetes'
  must "$install --check --lang es"
  says 'esto instala el que elijas'
  says 'Nada cambió'
  must "$install --check --engine podman"
  says 'this installs Podman'
  must_not "$install --engine containerd"
  says 'not an engine'
  # An older system has no Podman for the panel, and gets Docker without a question.
  must 'cp -L /etc/os-release /etc/os-release.new && sed -i "s/^VERSION_ID=.*/VERSION_ID=\"12\"/" /etc/os-release.new && ln -sf os-release.new /etc/os-release'
  must "$install --check"
  says 'this installs Docker'
  must_not "$install --engine podman"
  says 'has no Podman that OpenDeploy can use'
  must 'rm /etc/os-release.new && ln -sf ../usr/lib/os-release /etc/os-release'
  must 'test ! -e /opt/opendeploy && ! command -v docker && ! command -v podman'

  # A new installation is on the Internet, and waits for its administrator. With
  # somebody in front, it asks which engine, also when the script arrives in its
  # input. Without anybody, it is Docker.
  case "$server" in
  debian) must "echo | script -qec 'cat /root/install.sh | sh -s -- --image registry.test:5000/opendeploy' /dev/null" && says 'Which one do you want' ;;
  podman) must "echo 2 | script -qec 'cat /root/install.sh | sh -s -- --image registry.test:5000/opendeploy' /dev/null" && says 'Which one do you want' ;;
  *) must "$install" ;;
  esac
  if [ "$server" = podman ]; then must 'command -v podman && ! command -v docker'; else must 'command -v docker && ! command -v podman'; fi
  must "$install --check"
  if [ "$server" = podman ]; then says 'Podman .* The panel uses it'; else says 'Docker .*, with Compose'; fi
  must 'mkdir -p /etc/kubernetes/manifests'
  must "$install --check"
  says 'also runs Kubernetes'
  must 'rm -r /etc/kubernetes'
  if [ "$server" = podman ]; then must_not "$install --engine docker"; else must_not "$install --engine podman"; fi
  says 'does not install .* next to it'
  must "$install"
  says 'is running'
  says 'create the first administrator'
  says "https://[0-9.]*:9700"
  says 'Its fingerprint is [0-9A-F:]*$'
  status | grep -q '"setupRequired":true' || fail "it does not ask for its first administrator"
  outside -c "/tmp/$server" -X POST -H 'Content-Type: application/json' -H "Origin: https://$run-$server:9700" \
    -d '{"email": "ana@example.com", "password": "only for this test, and then it is gone"}' "https://$run-$server:9700/api/v1/setup" >"$work/$server.session" || fail "nobody can create the first administrator"
  key=$(sed -n 's/.*"key":"\([^"]*\)".*/\1/p' "$work/$server.session")
  must "grep -q '^OPENDEPLOY_TLS_HOSTS=[0-9]' /opt/opendeploy/.env"

  # Again, with another port and a name that somebody wrote: it keeps the data.
  must "sed -i 's/^OPENDEPLOY_TLS_HOSTS=/&panel.example.com,/' /opt/opendeploy/.env"
  must "$install --port 9800"
  says 'the version before was'
  if grep -q 'first administrator' "$out"; then fail "it asks again for the first administrator"; fi
  status 9800 | grep -q '"setupRequired":false' || fail "the update lost the administrator"
  must 'grep -q "^OPENDEPLOY_TLS_HOSTS=panel.example.com,[0-9]" /opt/opendeploy/.env'
  must 'openssl s_client -connect 127.0.0.1:9800 </dev/null 2>/dev/null | openssl x509 -noout -ext subjectAltName'
  says 'panel.example.com'
  must "$install"
  status 9800 >/dev/null || fail "another update did not keep the port"

  # The button of the panel. The other version has the same data, port and names.
  until_panel "\"version\":\"$version\""
  says '"updates":true'
  update "$next"
  until_panel "\"version\":\"$next\".*\"updating\":\"\""
  says '"failure":null'
  must "grep -q '^OPENDEPLOY_VERSION=$next$' /opt/opendeploy/.env"
  must 'grep -q "^OPENDEPLOY_TLS_HOSTS=panel.example.com,[0-9]" /opt/opendeploy/.env'
  if api POST /panel/update -d "{\"version\": \"$version\"}"; then fail "the button goes back to an old version"; fi
  says not_newer

  # One that does not start goes back by itself, with the data of before.
  update "$broken"
  until_panel "\"version\":\"$next\".*\"failure\":{\"version\":\"$broken\""
  says 'I do not start'
  says "La $next está funcionando de nuevo"
  must "grep -q '^OPENDEPLOY_VERSION=$next$' /opt/opendeploy/.env"
  status 9800 | grep -q '"setupRequired":false' || fail "going back lost the administrator"
  # Nothing of it stays.
  engine=docker
  [ "$server" != podman ] || engine=podman
  must_not "$engine ps --all --format '{{.Names}}' | grep opendeploy-host"

  test_engine

  # What the panel says to do when nobody created the administrator in time.
  if [ "$server" = podman ]; then
    must 'systemctl restart opendeploy'
  else
    must 'cd / && docker compose -p opendeploy restart'
  fi
  tries=0
  until status 9800 >/dev/null; do
    tries=$((tries + 1))
    [ "$tries" -lt 60 ] || fail "it does not come back after a restart of the panel"
    sleep 1
  done
  # The panel restarts the server, and comes back with it. It asks once: the server
  # does not start again a second time.
  outside --show-error --fail-with-body --max-time 120 -b "/tmp/$server" -H "OpenDeploy-Session-Key: $key" -X POST -H "Origin: https://$run-$server:9800" "https://$run-$server:9800/api/v1/servers/1/restart" >"$out" 2>&1 ||
    { cat "$out" >&2; fail "the panel does not restart the server"; }
  tries=0
  while [ "$(docker inspect --format '{{.RestartCount}}' "$run-$server")" = 0 ]; do
    tries=$((tries + 1))
    [ "$tries" -lt 120 ] || fail "the server did not restart"
    sleep 1
  done
  tries=0
  until status 9800 >/dev/null 2>&1; do
    tries=$((tries + 1))
    [ "$tries" -lt 90 ] || fail "it does not come back after a restart of the server"
    sleep 1
  done
  must 'systemd-run --quiet --on-active=1h systemctl poweroff'

  # One that somebody installed in another way is not of the script.
  must 'mv /opt/opendeploy /opt/other'
  must_not "$install --port 9900"
  says 'did not install'
  echo "ok $server"
  finished=yes
}

docker network create --label io.opendeploy.test=1 "$run" >/dev/null
docker run --detach --rm --name "$run-registry" --network "$run" --network-alias registry.test --publish 127.0.0.1::5000 \
  --label io.opendeploy.test=1 --label "io.opendeploy.run=$run" registry:3 >/dev/null
port=$(docker port "$run-registry" 5000/tcp | sed -n '1s/.*://p')
docker run --detach --rm --name "$run-client" --network "$run" --entrypoint sleep \
  --label io.opendeploy.test=1 --label "io.opendeploy.run=$run" curlimages/curl:8.17.0 3600 >/dev/null
docker tag "$panel:$version" "localhost:$port/opendeploy:latest"
docker tag "$panel:$next" "localhost:$port/opendeploy:$next"
broken_recipe | docker build --quiet --label io.opendeploy.test=1 --tag "localhost:$port/opendeploy:$broken" - >/dev/null
for tag in latest "$next" "$broken"; do docker push --quiet "localhost:$port/opendeploy:$tag" >/dev/null; done

# Each server is apart from the others, so they go at the same time.
pids=''
for name in "$@"; do
  # A command that fails without a word must not look like a test that passed.
  (finished=no; trap '[ "$finished" = yes ] || echo "FAIL $name" >&2' EXIT; test_server "$name") &
  pids="$pids $!"
done
result=0
for pid in $pids; do
  wait "$pid" || result=1
done
exit "$result"
