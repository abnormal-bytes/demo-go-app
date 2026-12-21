
# redis (added by make clone)
REDIS_URL ?= redis://localhost:16379/0
DEV_ENV += REDIS_URL="$(REDIS_URL)"
