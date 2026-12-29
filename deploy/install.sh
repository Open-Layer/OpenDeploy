#!/bin/sh
# Installs OpenDeploy on this server, or updates the one that it installed:
#
#   curl -fsSL https://open-layer.github.io/OpenDeploy/install.sh | sudo sh
#
# First it looks at what the server has, and it stops before changing anything
# when something is in the way. "--check" only looks. "--help" lists the options.
# When another version does not start, it puts back the one of before.
#
# The panel runs this same script when somebody updates it with its button.
#
# What it changes:
#   - /opt/opendeploy, with the settings of the panel.
#   - The container and the volume of the panel.
#   - Docker, with the script of Docker, only when the server has no Docker nor
#     Podman.
# It never changes the firewall, SSH, the users, a Swarm or a Kubernetes.
#
# See deploy/README.md and docs/adr/0026-installer.md.

set -eu

# The website changes this line in its copy in Spanish.
language=en

folder=/opt/opendeploy
units=/etc/containers/systemd
socket=/var/run/docker.sock
registry=ghcr.io/open-layer/opendeploy
guide=https://github.com/Open-Layer/OpenDeploy/blob/main/deploy/README.md

# --- What it says ---

# text chooses between English and Spanish.
text() {
  if [ "$language" = es ]; then printf '%s' "$2"; else printf '%s' "$1"; fi
}
line() { printf '%s\n' "$(text "$1" "$2")"; }
good() { printf '  %sok%s  %s\n' "$green" "$plain" "$(text "$1" "$2")"; }
note() { printf '  %s!%s   %s\n' "$yellow" "$plain" "$(text "$1" "$2")"; }
step() { printf '\n%s%s%s\n' "$bold" "$(text "$1" "$2")" "$plain"; }
stop() {
  printf '\n%s%s%s %s\n' "$red" "$(text 'Stopped:' 'Me detuve:')" "$plain" "$(text "$1" "$2")" >&2
  exit 1
}

green='' yellow='' red='' bold='' plain=''
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
  green=$(printf '\033[32m') yellow=$(printf '\033[33m') red=$(printf '\033[31m')
  bold=$(printf '\033[1m') plain=$(printf '\033[0m')
fi

help() {
  line "Installs OpenDeploy, or updates it.

  --check           only look at the server, and change nothing
  --version X.Y.Z   install that version, and not the last one
  --port PORT       publish the panel on another port (9700)
  --bind ADDRESS    publish it only on that address, as 127.0.0.1
  --image NAME      use another image, as one that you built here
  --lang en|es      the language of these messages
  --help            this text" "Instala OpenDeploy, o lo actualiza.

  --check           solo revisa el servidor, sin cambiar nada
  --version X.Y.Z   instala esa versión, y no la última
  --port PUERTO     publica el panel en otro puerto (9700)
  --bind DIRECCIÓN  lo publica solo en esa dirección, como 127.0.0.1
  --image NOMBRE    usa otra imagen, como una que construiste aquí
  --lang en|es      el idioma de estos mensajes
  --help            este texto"
}

# --- What the server has ---

has() { command -v "$1" >/dev/null 2>&1; }

# fetch writes what an address answers.
fetch() {
  if has curl; then
    curl -fsSL --max-time "${2:-60}" "$1"
  elif has wget; then
    wget -qO- -T "${2:-60}" "$1"
  else
    return 1
  fi
}

# listening says whether a program uses a TCP port. 0A is that state.
listening() {
  cat /proc/net/tcp /proc/net/tcp6 2>/dev/null |
    awk -v port=":$(printf '%04X' "$1")" '$4 == "0A" && substr($2, length($2) - 4) == port { found = 1 } END { exit !found }'
}

# setting reads one from an installation that is already here.
setting() { [ ! -f "$folder/.env" ] || sed -n "s/^$1=//p" "$folder/.env" | head -n 1; }

# kubernetes names the one of this server, if there is one.
kubernetes() {
  if [ -d /etc/rancher/k3s ] || has k3s; then echo K3s
  elif [ -d /etc/rancher/rke2 ] || has rke2; then echo RKE2
  elif [ -d /var/snap/microk8s ] || has microk8s; then echo MicroK8s
  elif [ -d /var/lib/k0s ] || has k0s; then echo k0s
  elif [ -d /etc/kubernetes/manifests ] || has kubelet; then echo Kubernetes
  fi
}

is_ipv4() { printf '%s\n' "$1" | grep -Eq '^([0-9]{1,3}\.){3}[0-9]{1,3}$'; }

is_private() {
  case "$1" in
  10.* | 127.* | 169.254.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].*) return 0 ;;
  100.6[4-9].* | 100.[7-9][0-9].* | 100.1[01][0-9].* | 100.12[0-7].*) return 0 ;;
  esac
  return 1
}

# local_address is the one that this server uses to go out. It sends nothing.
local_address() {
  found=$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n 1)
  [ -n "$found" ] || found=$(hostname -I 2>/dev/null | cut -d ' ' -f 1) || true
  if is_ipv4 "$found"; then echo "$found"; fi
}

# public_address is the one of the Internet. Many clouds give the server a private
# address, and then only somebody from outside can say the other one.
public_address() {
  if [ -n "$1" ] && ! is_private "$1"; then
    echo "$1"
    return
  fi
  found=$(fetch https://checkip.amazonaws.com 5 2>/dev/null | head -n 1) || true
  if is_ipv4 "$found"; then echo "$found"; fi
}

# look finds out what is here, and stops when the panel cannot be installed.
look() {
  step "Looking at this server" "Reviso este servidor"

  [ "$(uname -s)" = Linux ] || stop "OpenDeploy needs a server with Linux." "OpenDeploy necesita un servidor con Linux."
  case "$(uname -m)" in
  x86_64 | amd64 | aarch64 | arm64) ;;
  *) stop "there is no image for the processor of this server, $(uname -m). OpenDeploy needs amd64 or arm64." \
    "no hay imagen para el procesador de este servidor, $(uname -m). OpenDeploy necesita amd64 o arm64." ;;
  esac
  [ "$(id -u)" = 0 ] || stop "it needs root. Run it with sudo." "necesita root. Ejecútalo con sudo."
  name=$( (. /etc/os-release && echo "${PRETTY_NAME:-Linux}") 2>/dev/null) || name=Linux
  good "$name, $(uname -m)" "$name, $(uname -m)"

  cluster=$(kubernetes)
  look_for_engine
  look_for_panel

  memory=$(awk '/^MemAvailable:/ { print int($2 / 1024) }' /proc/meminfo)
  disk=$(df -Pk /var/lib | awk 'NR == 2 { print int($4 / 1024) }')
  if [ "$memory" -lt 256 ]; then
    note "Only $memory MB of memory are free. The panel can need 256." "Solo hay $memory MB de memoria libres. El panel puede necesitar 256."
  elif [ "$disk" -lt 1024 ]; then
    note "Only $disk MB of disk are free." "Solo hay $disk MB de disco libres."
  else
    good "$memory MB of memory and $((disk / 1024)) GB of disk are free" "$memory MB de memoria y $((disk / 1024)) GB de disco libres"
  fi

  if [ "$port" != "$(setting OPENDEPLOY_PORT)" ]; then
    if listening "$port"; then
      stop "another program uses the port $port. Choose another one with --port." "otro programa usa el puerto $port. Elige otro con --port."
    fi
    good "The port $port is free" "El puerto $port está libre"
  fi
  for web in 80 443; do
    if [ "$installed" = no ] && listening "$web"; then
      note "Something uses the port $web. The panel works, and its domains will need that port." "Algo usa el puerto $web. El panel funciona, y sus dominios necesitarán ese puerto."
    fi
  done
}

# look_for_engine sets engine to docker or podman, or to none when Docker has to
# be installed.
look_for_engine() {
  engine=none
  # The package podman-docker gives Podman the name of Docker.
  if has docker && ! docker --version 2>/dev/null | grep -qi podman; then
    engine=docker
    case "$(readlink -f "$(command -v docker)")" in
    */snap | /snap/*) stop "this Docker comes from snap, which cannot read the files of the panel. Install the one of Docker: https://docs.docker.com/engine/install" \
      "este Docker viene de snap, que no puede leer los archivos del panel. Instala el de Docker: https://docs.docker.com/engine/install" ;;
    esac
    [ -S "$socket" ] && docker version >/dev/null 2>&1 ||
      stop "Docker is installed, and it does not answer. Start it with: systemctl enable --now docker" \
        "Docker está instalado y no responde. Arráncalo con: systemctl enable --now docker"
    api=$(docker version --format '{{.Server.APIVersion}}')
    [ "${api#1.}" -ge 40 ] || stop "this Docker is too old. OpenDeploy needs 19.03 or later." "este Docker es demasiado antiguo. OpenDeploy necesita 19.03 o posterior."
    docker compose version >/dev/null 2>&1 ||
      stop "this Docker has no Compose. Install its package, docker-compose-plugin or docker-compose-v2, and run this again." \
        "este Docker no tiene Compose. Instala su paquete, docker-compose-plugin o docker-compose-v2, y ejecuta esto de nuevo."
    good "Docker $(docker version --format '{{.Server.Version}}'), with Compose" "Docker $(docker version --format '{{.Server.Version}}'), con Compose"
    if [ "$(docker info --format '{{.Swarm.LocalNodeState}}' 2>/dev/null)" = active ]; then
      note "This server is part of a Swarm. The panel sees its containers, and it does not manage nor change the Swarm." \
        "Este servidor es parte de un Swarm. El panel ve sus contenedores, y no administra ni cambia el Swarm."
    fi
  elif has podman; then
    engine=podman
    version_of=$(podman version --format '{{.Client.Version}}')
    major=${version_of%%.*} minor=${version_of#*.} minor=${minor%%.*}
    { [ "$major" -gt 4 ] || { [ "$major" -eq 4 ] && [ "$minor" -ge 4 ]; }; } ||
      stop "this Podman is too old, $version_of. OpenDeploy needs 4.4 or later." "este Podman es demasiado antiguo, $version_of. OpenDeploy necesita 4.4 o posterior."
    [ -d /run/systemd/system ] || stop "with Podman the panel needs systemd, and this server does not use it." "con Podman el panel necesita systemd, y este servidor no lo usa."
    good "Podman $version_of. The panel uses it, and Docker is not needed" "Podman $version_of. El panel lo usa, y no hace falta Docker"
  fi

  if [ "$engine" = none ]; then
    # The packages of Docker replace the ones of containerd that a cluster uses.
    [ -z "$cluster" ] || stop "this server runs $cluster and has no Docker, and installing it here could break the cluster. Use another server, or install Docker yourself and run this again." \
      "este servidor tiene $cluster y no tiene Docker, e instalarlo aquí podría romper el clúster. Usa otro servidor, o instala Docker por tu cuenta y ejecuta esto de nuevo."
    ! has containerd || stop "this server has containerd without Docker, and installing Docker would replace it. Install Docker yourself and run this again: https://docs.docker.com/engine/install" \
      "este servidor tiene containerd sin Docker, e instalar Docker lo reemplazaría. Instala Docker por tu cuenta y ejecuta esto de nuevo: https://docs.docker.com/engine/install"
    if [ -f /.dockerenv ] && [ ! -d /run/systemd/system ]; then
      stop "this is a container, and not a server." "esto es un contenedor, y no un servidor."
    fi
    good "There is no Docker nor Podman: this installs Docker" "No hay Docker ni Podman: esto instala Docker"
  elif [ -n "$cluster" ]; then
    note "This server also runs $cluster. The panel does not manage it nor change it." "Este servidor también tiene $cluster. El panel no lo administra ni lo cambia."
  fi
}

# look_for_panel sets installed to yes when this script installed one here.
look_for_panel() {
  installed=no
  if [ -f "$folder/.env" ]; then
    installed=yes
    before=$(setting OPENDEPLOY_VERSION)
    [ "$(setting ENGINE)" = "$engine" ] || stop "the panel of this server uses $(setting ENGINE), and that is not here anymore." "el panel de este servidor usa $(setting ENGINE), que ya no está aquí."
    good "OpenDeploy $before is here: this updates it, and keeps its data and its settings" "OpenDeploy $before está aquí: esto lo actualiza, y conserva sus datos y sus ajustes"
    return
  fi
  other=''
  case "$engine" in
  docker) other=$(docker ps --all --quiet --filter label=com.docker.compose.project=opendeploy) ;;
  podman) other=$(podman ps --all --quiet --filter name='^opendeploy$') ;;
  esac
  [ -z "$other" ] || stop "this server has an OpenDeploy that this script did not install. Update it as you installed it: $guide" \
    "este servidor tiene un OpenDeploy que este programa no instaló. Actualízalo como lo instalaste: $guide"
  if [ "$engine" != none ] && "$engine" volume inspect opendeploy_data >/dev/null 2>&1; then
    note "The data of a previous OpenDeploy is here, in the volume opendeploy_data. The panel starts with it." \
      "Los datos de un OpenDeploy anterior están aquí, en el volumen opendeploy_data. El panel empieza con ellos."
  fi
}

# --- What it changes ---

install_docker() {
  step "Installing Docker, with the script of Docker" "Instalo Docker, con el programa de Docker"
  script=$(mktemp)
  # From a file, and not as it arrives: half of a script never runs.
  fetch https://get.docker.com >"$script" || stop "https://get.docker.com does not answer." "https://get.docker.com no responde."
  if ! sh "$script" >"$script.log" 2>&1; then
    tail -n 15 "$script.log" >&2
    stop "Docker could not be installed. Install it as https://docs.docker.com/engine/install says, and run this again." \
      "no se pudo instalar Docker. Instálalo como dice https://docs.docker.com/engine/install, y ejecuta esto de nuevo."
  fi
  rm -f "$script" "$script.log"
  systemctl enable --now docker >/dev/null 2>&1 || true
  tries=0
  until docker version >/dev/null 2>&1; do
    tries=$((tries + 1))
    [ "$tries" -lt 60 ] || stop "Docker was installed, and it does not start. Look at: journalctl -u docker" "Docker se instaló y no arranca. Mira: journalctl -u docker"
    sleep 1
  done
  engine=docker
  good "Docker $(docker version --format '{{.Server.Version}}')" "Docker $(docker version --format '{{.Server.Version}}')"
}

# get_image downloads the image, and sets version to the one that it has.
get_image() {
  step "Downloading OpenDeploy" "Descargo OpenDeploy"
  wanted=${version:-latest}
  if ! "$engine" pull --quiet "$image:$wanted" >/dev/null 2>&1; then
    # Only an image that somebody chose can be one that is already here.
    [ "$image" != "$registry" ] && "$engine" image inspect "$image:$wanted" >/dev/null 2>&1 ||
      stop "the image $image:$wanted could not be downloaded. Look at the connection of this server, and at the number of the version." \
        "no se pudo descargar la imagen $image:$wanted. Revisa la conexión de este servidor y el número de la versión."
  fi
  if [ -z "$version" ]; then
    version=$("$engine" image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' "$image:latest")
    # The settings name the version, so nothing changes until the next update.
    "$engine" tag "$image:latest" "$image:$version"
  fi
  good "OpenDeploy $version" "OpenDeploy $version"
}

# keep saves the files of the version of before, to be able to go back.
keep() {
  rm -rf "$folder/before"
  mkdir -p "$folder/before"
  for file in "$folder/.env" "$folder/compose.yaml" "$units/opendeploy.container"; do
    if [ -f "$file" ]; then cp "$file" "$folder/before/"; fi
  done
}

write_settings() {
  hosts=$(setting OPENDEPLOY_TLS_HOSTS)
  here=$(local_address)
  outside=$here
  if [ "$bind" = 0.0.0.0 ]; then
    outside=$(public_address "$here")
  fi
  if [ "$installed" = no ]; then
    # The certificate of the panel is for the addresses that people will open.
    hosts=$here
    if [ -n "$outside" ] && [ "$outside" != "$here" ]; then hosts="$outside${here:+,$here}"; fi
  fi
  group=''
  [ "$engine" = podman ] || group=$(stat -c %g "$socket")
  mkdir -p "$folder"
  cat >"$folder/.env.new" <<SETTINGS
# The settings of OpenDeploy. The script that installs it wrote them, and keeps
# them in an update. After changing one, run the script again.
ENGINE=$engine
OPENDEPLOY_IMAGE=$image
OPENDEPLOY_VERSION=$version
OPENDEPLOY_BIND=$bind
OPENDEPLOY_PORT=$port
OPENDEPLOY_TLS_HOSTS=$hosts
DOCKER_GID=$group
SETTINGS
  mv "$folder/.env.new" "$folder/.env"
}

# The two files are the ones of deploy/, without the build. A test compares them.
write_compose() {
  cat >"$folder/compose.yaml" <<'COMPOSE'
# OpenDeploy, as its script installs it. An update writes this file again: change
# the file .env, next to it.
name: opendeploy

services:
  opendeploy:
    image: ${OPENDEPLOY_IMAGE}:${OPENDEPLOY_VERSION}
    restart: unless-stopped
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true
    group_add:
      - "${DOCKER_GID:?set DOCKER_GID to the group of /var/run/docker.sock}"
    ports:
      - "${OPENDEPLOY_BIND:-0.0.0.0}:${OPENDEPLOY_PORT:-9700}:9700"
    environment:
      OPENDEPLOY_TLS_HOSTS: ${OPENDEPLOY_TLS_HOSTS:-}
    volumes:
      - data:/data
      - /var/run/docker.sock:/var/run/docker.sock

volumes:
  data:
COMPOSE
}

write_unit() {
  mkdir -p "$units"
  cat >"$units/opendeploy.container" <<UNIT
# OpenDeploy, as its script installs it. An update writes this file again: change
# $folder/.env.
[Unit]
Description=OpenDeploy
Requires=podman.socket
After=podman.socket

[Container]
ContainerName=opendeploy
Image=$image:$version
User=0
Group=0
DropCapability=all
NoNewPrivileges=true
ReadOnly=true
SecurityLabelDisable=true
PublishPort=$bind:$port:9700
Environment=OPENDEPLOY_TLS_HOSTS=$hosts
Volume=opendeploy_data:/data:U
Volume=%t/podman/podman.sock:/var/run/docker.sock
HealthCmd=["/opendeploy","healthcheck"]
HealthInterval=30s
HealthTimeout=5s
HealthStartPeriod=15s
HealthRetries=3

[Service]
Restart=always

[Install]
WantedBy=default.target
UNIT
}

start_panel() {
  step "Starting the panel" "Arranco el panel"
  if [ "$engine" = docker ]; then
    write_compose
    logs="docker compose -p opendeploy logs"
    restart="sudo docker compose -p opendeploy restart"
  else
    write_unit
    logs="journalctl --no-pager --unit opendeploy"
    restart="sudo systemctl restart opendeploy"
    systemctl enable --quiet --now podman.socket
  fi
  up || failed
}

# up starts what the files say, and waits until the panel works.
up() {
  if [ "$engine" = docker ]; then
    docker compose --project-directory "$folder" up --detach >/dev/null 2>&1 || return 1
    tries=0 first=''
    while :; do
      # How many times it started again, and how it is. With --wait, Compose waits
      # forever for one that starts again and again.
      now=$(docker inspect --format '{{.RestartCount}} {{if .State.Health}}{{.State.Health.Status}}{{end}}' opendeploy-opendeploy-1 2>/dev/null) || return 1
      [ "${now#* }" != healthy ] || return 0
      first=${first:-${now%% *}} tries=$((tries + 1))
      if [ "$((${now%% *} - first))" -ge 3 ] || [ "$tries" -ge 120 ]; then return 1; fi
      sleep 1
    done
  fi
  systemctl daemon-reload
  systemctl restart opendeploy >/dev/null 2>&1 || return 1
  tries=0
  until podman healthcheck run opendeploy >/dev/null 2>&1; do
    tries=$((tries + 1))
    [ "$tries" -lt 60 ] || return 1
    sleep 1
  done
}

failed() {
  $logs 2>&1 | tail -n 15 >&2
  if [ "$installed" = no ]; then
    stop "the panel does not start. Its log is above." "el panel no arranca. Su registro está arriba."
  fi
  if go_back; then
    stop "OpenDeploy $version does not start here, and its log is above. $before is running again, with its data." \
      "OpenDeploy $version no arranca aquí, y su registro está arriba. La $before está funcionando de nuevo, con sus datos."
  fi
  stop "the panel does not start with the version $version, nor with the one of before. Its data is there. To go back to $before: $guide#go-back-to-the-previous-version" \
    "el panel no arranca con la versión $version, ni con la de antes. Sus datos siguen ahí. Para volver a la $before: $guide#go-back-to-the-previous-version"
}

# go_back starts the version of before, with the files and the database that it
# had.
go_back() {
  [ -f "$folder/before/.env" ] || return 1
  step "Going back to OpenDeploy $before" "Vuelvo a OpenDeploy $before"
  if [ "$engine" = docker ]; then
    docker compose --project-directory "$folder" stop >/dev/null 2>&1 || return 1
  else
    systemctl stop opendeploy >/dev/null 2>&1 || true
  fi
  data=$("$engine" volume inspect --format '{{.Mountpoint}}' opendeploy_data) || return 1
  # The panel copies its database before a version changes it, and the version of
  # before does not read the one that changed. The names have the time.
  copy=$(find "$data/backups" -name 'opendeploy-*-before-*.db' -newer "$folder/before/.env" 2>/dev/null | sort | head -n 1)
  if [ -n "$copy" ]; then
    rm -f "$data/opendeploy.db-wal" "$data/opendeploy.db-shm"
    cp -p "$copy" "$data/opendeploy.db" || return 1
  fi
  cp "$folder/before/.env" "$folder/.env" || return 1
  if [ "$engine" = docker ]; then
    cp "$folder/before/compose.yaml" "$folder/compose.yaml" || return 1
  else
    cp "$folder/before/opendeploy.container" "$units/opendeploy.container" || return 1
  fi
  up
}

# needs_setup says whether the panel waits for its first administrator.
needs_setup() {
  at=$bind
  [ "$at" != 0.0.0.0 ] || at=127.0.0.1
  if has curl; then
    curl -fsk --max-time 10 "https://$at:$port/api/v1/status"
  else
    wget -qO- --no-check-certificate -T 10 "https://$at:$port/api/v1/status"
  fi 2>/dev/null | grep -q '"setupRequired":true'
}

finish() {
  if [ "$installed" = yes ]; then
    step "OpenDeploy $version is running, and the version before was $before." "OpenDeploy $version está funcionando, y la versión de antes era $before."
  else
    step "OpenDeploy $version is running." "OpenDeploy $version está funcionando."
  fi

  server=$(text SERVER SERVIDOR)
  case "$bind" in
  127.*)
    line "
  It only answers on this server. Open a tunnel from your computer:

    ssh -N -L $port:127.0.0.1:$port root@${here:-$server}

  And then:  https://localhost:$port" "
  Solo responde en este servidor. Abre un túnel desde tu computadora:

    ssh -N -L $port:127.0.0.1:$port root@${here:-$server}

  Y después:  https://localhost:$port"
    ;;
  0.0.0.0) printf '\n  https://%s:%s\n' "${outside:-${here:-$server}}" "$port" ;;
  *) printf '\n  https://%s:%s\n' "$bind" "$port" ;;
  esac

  if needs_setup; then
    line "
  Open it now and create the first administrator: until then, whoever opens it
  first becomes the owner of the panel. That page closes in one hour. To open it
  again:

    $restart" "
  Ábrelo ahora y crea el primer administrador: hasta entonces, quien lo abra
  primero se queda con el panel. Esa página se cierra en una hora. Para volver a
  abrirla:

    $restart"
  fi

  line "
  - The browser warns about the certificate, because the panel created it. Accept
    it, or give the panel a domain later." "
  - El navegador avisa del certificado, porque lo creó el panel. Acéptalo, o dale
    un dominio al panel más adelante."
  if has openssl; then
    print=$(openssl s_client -connect "$at:$port" </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256 2>/dev/null | cut -d = -f 2) || true
    [ -z "$print" ] || line "    Its fingerprint is $print" "    Su huella es $print"
  fi
  if [ "$bind" = 0.0.0.0 ]; then
    line "  - If it does not open, allow the TCP port $port in the firewall of your provider." \
      "  - Si no abre, permite el puerto TCP $port en el firewall de tu proveedor."
  fi
  line "  - To update it, run this again. The settings are in $folder." "  - Para actualizarlo, ejecuta esto de nuevo. Los ajustes están en $folder.
"
}

# Everything runs from here, so half of a download does nothing.
main() {
  version='' image='' port='' bind='' only_check=no
  while [ $# -gt 0 ]; do
    option=$1
    case "$option" in
    --check) only_check=yes ;;
    --help | -h) help && exit 0 ;;
    --version | --port | --bind | --image | --lang)
      [ $# -gt 1 ] || stop "$option needs a value." "a $option le falta un valor."
      shift
      case "$option" in
      --version) version=${1#v} ;;
      --port) port=$1 ;;
      --bind) bind=$1 ;;
      --image) image=$1 ;;
      --lang) language=$1 ;;
      esac
      ;;
    *) stop "the option $option does not exist. --help lists them." "la opción $option no existe. --help las muestra." ;;
    esac
    shift
  done
  [ -n "$port" ] || port=$(setting OPENDEPLOY_PORT)
  [ -n "$bind" ] || bind=$(setting OPENDEPLOY_BIND)
  [ -n "$image" ] || image=$(setting OPENDEPLOY_IMAGE)
  port=${port:-9700} bind=${bind:-0.0.0.0} image=${image:-$registry}
  # They go to files that other programs read.
  printf '%s\n' "$version" | grep -Eq '^[0-9A-Za-z.-]*$' || stop "that is not a version." "eso no es una versión."
  printf '%s\n' "$image" | grep -Eq '^[0-9A-Za-z./:_-]+$' || stop "that is not an image." "eso no es una imagen."
  printf '%s\n' "$port" | grep -Eq '^[1-9][0-9]{0,4}$' && [ "$port" -le 65535 ] || stop "that is not a port." "eso no es un puerto."
  is_ipv4 "$bind" || stop "$bind is not an address of IPv4." "$bind no es una dirección de IPv4."
  # A setting of whoever runs this must not take the panel to another Docker.
  unset DOCKER_CONTEXT CONTAINER_HOST
  export DOCKER_HOST="unix://$socket"

  look
  if [ "$only_check" = yes ]; then
    step "OpenDeploy can be installed here. Nothing changed." "OpenDeploy se puede instalar aquí. Nada cambió."
    exit 0
  fi
  [ "$engine" != none ] || install_docker
  get_image
  [ "$installed" = no ] || keep
  write_settings
  start_panel
  finish
}

main "$@"
