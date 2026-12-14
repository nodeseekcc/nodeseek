FROM debian:bookworm-slim
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl gpg socat iproute2 dbus openssl && \
    curl -fsSL https://pkg.cloudflareclient.com/pubkey.gpg -o /tmp/cloudflare-key && \
    gpg --dearmor --output /usr/share/keyrings/warp.gpg /tmp/cloudflare-key && \
    echo 'deb [signed-by=/usr/share/keyrings/warp.gpg] https://pkg.cloudflareclient.com/ bookworm main' >/etc/apt/sources.list.d/warp.list && \
    apt-get update && apt-get install -y --no-install-recommends cloudflare-warp && \
    rm -rf /var/lib/apt/lists/*
CMD ["warp-svc"]
