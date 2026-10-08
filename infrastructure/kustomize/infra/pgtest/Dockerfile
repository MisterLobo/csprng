# syntax=docker/dockerfile:1

# ============================================================
# Stage 1: Build Apache AGE against Percona PostgreSQL 18
# ============================================================

FROM percona/percona-distribution-postgresql:18.6 AS builder

USER root

ARG AGE_VERSION=release/PG18/1.8.0

# ------------------------------------------------------------
# Percona repository
# ------------------------------------------------------------

RUN dnf install -y \
        https://repo.percona.com/yum/percona-release-latest.noarch.rpm \
    && dnf clean all \
    && percona-release setup ppg18

# ------------------------------------------------------------
# Base build dependencies
# ------------------------------------------------------------
RUN dnf config-manager --set-enabled ol9_codeready_builder

RUN dnf install -y \
        gcc \
        gcc-c++ \
        make \
        git \
        bison \
        flex \
        readline \
        readline-devel \
        zlib \
        zlib-devel \
        perl \
        #perl-IPC-Run \
    && dnf clean all \
    && rm -rf /var/cache/dnf


# ------------------------------------------------------------
# Install PostgreSQL 18 development files
# ------------------------------------------------------------

RUN dnf install -y \
        percona-postgresql18-devel \
    && dnf clean all \
    && rm -rf /var/cache/dnf

# ------------------------------------------------------------
# Verify PostgreSQL installation
# ------------------------------------------------------------

RUN set -eux; \
    /usr/pgsql-18/bin/pg_config --version; \
    /usr/pgsql-18/bin/pg_config --bindir; \
    /usr/pgsql-18/bin/pg_config --libdir; \
    /usr/pgsql-18/bin/pg_config --includedir-server; \
    /usr/pgsql-18/bin/pg_config --pgxs

RUN set -eux; \
    test -f "$(/usr/pgsql-18/bin/pg_config --pgxs)"; \
    test -f "$(/usr/pgsql-18/bin/pg_config --includedir-server)/postgres.h"

# ------------------------------------------------------------
# Clone Apache AGE
# ------------------------------------------------------------

RUN git clone \
        --depth 1 \
        --branch "${AGE_VERSION}" \
        https://github.com/apache/age.git \
        /tmp/age

WORKDIR /tmp/age

# ------------------------------------------------------------
# Build Apache AGE
# ------------------------------------------------------------

RUN set -eux; \
    PG_CONFIG=/usr/pgsql-18/bin/pg_config \
    CFLAGS="-O2 -fPIC"; \
    make \
        PG_CONFIG="$PG_CONFIG" \
        CFLAGS="$CFLAGS" \
        -j"$(nproc)"

# ------------------------------------------------------------
# Install Apache AGE
# ------------------------------------------------------------

RUN set -eux; \
    make \
        PG_CONFIG=/usr/pgsql-18/bin/pg_config \
        install

# ------------------------------------------------------------
# Verify AGE installation
# ------------------------------------------------------------

RUN set -eux; \
    test -f /usr/pgsql-18/lib/age.so; \
    test -f /usr/pgsql-18/share/extension/age.control; \
    ls -la /usr/pgsql-18/lib/age.so; \
    ls -la /usr/pgsql-18/share/extension/age*

# ============================================================
# Stage 2: Runtime
# ============================================================

FROM percona/percona-distribution-postgresql:18.6

USER root

# ------------------------------------------------------------
# Copy AGE shared library
# ------------------------------------------------------------

COPY --from=builder \
    /usr/pgsql-18/lib/age.so \
    /usr/pgsql-18/lib/age.so

# ------------------------------------------------------------
# Copy AGE extension control + SQL files
# ------------------------------------------------------------

COPY --from=builder \
    /usr/pgsql-18/share/extension/age.control \
    /usr/pgsql-18/share/extension/age.control

COPY --from=builder \
    /usr/pgsql-18/share/extension/age--*.sql \
    /usr/pgsql-18/share/extension/

# ------------------------------------------------------------
# Verify runtime installation
# ------------------------------------------------------------

RUN set -eux; \
    test -f /usr/pgsql-18/lib/age.so; \
    test -f /usr/pgsql-18/share/extension/age.control; \
    ls -la /usr/pgsql-18/lib/age.so; \
    ls -la /usr/pgsql-18/share/extension/age*; \
    echo "========================================"; \
    echo " Apache AGE installed successfully"; \
    echo " PostgreSQL: 18"; \
    echo " AGE:        1.8.0"; \
    echo "========================================"

USER postgres

CMD ["postgres"]
