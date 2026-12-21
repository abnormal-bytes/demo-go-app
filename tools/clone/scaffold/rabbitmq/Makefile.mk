
# rabbitmq (added by make clone)
AMQP_URL ?= amqp://testuser:testpassword@localhost:15672/
DEV_ENV += AMQP_URL="$(AMQP_URL)"
