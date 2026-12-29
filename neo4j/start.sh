#!/bin/sh
set -eu
export NEO4J_AUTH="neo4j/$NEO4J_AUTH_PASSWORD"; unset NEO4J_AUTH_PASSWORD
exec "$@"
