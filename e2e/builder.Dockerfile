# Linux test binary for Docker hosts with a different OS or architecture.
FROM ubuntu:24.04 AS builder
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ca-certificates curl git clang libdeflate-dev zlib1g-dev
WORKDIR /src
COPY scripts/install-blood.sh scripts/build-blood.sh scripts/
COPY blood/package.blood blood/package.lock blood/
RUN scripts/install-blood.sh /opt/blood
ENV PATH="/opt/blood:$PATH"
RUN cd blood && blood pkg fetch
COPY blood/ blood/
RUN scripts/build-blood.sh --static
FROM scratch
COPY --from=builder /src/dist/wp-ssh-bridge /
