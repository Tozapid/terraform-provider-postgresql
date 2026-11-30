ARG PGVERSION

# dummy_seclabel is compiled in its own stage: the compiler and the server
# headers stay out of the test image, which is then small enough to be cached
# by CI between runs.
FROM postgres:${PGVERSION:-latest} AS build

ARG PGVERSION
RUN apt-get update \
 && apt-get install -y --no-install-recommends build-essential postgresql-server-dev-${PGVERSION:-all} \
 && rm -rf /var/lib/apt/lists/*
COPY dummy_seclabel /opt/dummy_seclabel
WORKDIR /opt/dummy_seclabel
RUN make

FROM postgres:${PGVERSION:-latest}

COPY --from=build /opt/dummy_seclabel/dummy_seclabel.so /opt/dummy_seclabel/dummy_seclabel.so
