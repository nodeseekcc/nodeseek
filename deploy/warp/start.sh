#!/bin/sh
set -eu
mkdir -p /run/dbus /run/cloudflare-warp /var/log/cloudflare-warp
dbus-uuidgen --ensure
dbus-daemon --system --nopidfile
warp-svc >/dev/null 2>&1 &
daemon=$!
cli() { warp-cli --accept-tos "$@"; }
for i in $(seq 1 40); do
  cli status >/dev/null 2>&1 && break
  sleep 1
done
if [ ! -s /var/lib/cloudflare-warp/reg.json ]; then
  cli registration new
fi
cli mode proxy
cli proxy port 40000
cli connect
verified() {
  curl -fsS --max-time 8 --proxy socks5h://127.0.0.1:40000 https://www.cloudflare.com/cdn-cgi/trace 2>/dev/null | grep -Eq '^warp=(on|plus)$'
}
for i in $(seq 1 60); do
  if verified; then
    echo 'Cloudflare WARP verified'
    socat TCP4-LISTEN:40001,bind=172.28.64.2,reuseaddr,fork TCP4:127.0.0.1:40000 &
    listener=$!
    while kill -0 "$daemon" && kill -0 "$listener"; do
      sleep 60
      if ! verified; then
        echo 'WARP is down, closing the relay'
        exit 1
      fi
    done
    exit 1
  fi
  sleep 2
done
cli status
exit 1
