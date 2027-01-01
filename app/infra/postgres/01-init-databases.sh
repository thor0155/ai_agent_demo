#!/bin/bash
# Runs once on first start of the PostgreSQL container (empty data dir). It is
# idempotent: `task docker:postgres:init` re-runs it on an existing volume
# after a database is added.
# Each service owns its own database and user, and cannot connect to another's.
#
# In a subshell: the image's entrypoint sources a script that is not
# executable, and the strict mode must not leak into it.
(
set -euo pipefail

create() { # database user password
  psql -v ON_ERROR_STOP=1 -U postgres -v db="$1" -v user="$2" -v pw="$3" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN', :'user')
 WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'user') \gexec
ALTER ROLE :"user" PASSWORD :'pw';
SELECT format('CREATE DATABASE %I OWNER %I', :'db', :'user')
 WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'db') \gexec
REVOKE CONNECT ON DATABASE :"db" FROM PUBLIC;
SQL
}

create itsm_db itsm "$ITSM_DB_PASSWORD"
create agent_db agent "$AGENT_DB_PASSWORD"
# for the document search; only a superuser can create it
psql -v ON_ERROR_STOP=1 -U postgres -d agent_db -c 'CREATE EXTENSION IF NOT EXISTS vector'
)
