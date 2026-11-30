# Example Nomad job for an onsite Gameday server, published through Traefik
# using Nomad's built-in service discovery (no Consul required).
#
# Traefik must run with its Nomad provider enabled, e.g.:
#
#   [providers.nomad]
#     exposedByDefault = false
#     [providers.nomad.endpoint]
#       address = "http://127.0.0.1:4646"
#
# Adjust before use:
#   - var.hostname: the name the event network uses to reach Gameday. It is
#     also what the landing page advertises to other computers.
#   - var.image:    pin a release tag rather than tracking latest.
#   - The "gameday-data" host volume must be declared in the client config
#     of whichever nodes may run this job, e.g.:
#
#       client {
#         host_volume "gameday-data" {
#           path      = "/srv/gameday"
#           read_only = false
#         }
#       }
#
#   - Secrets live in Nomad Variables at nomad/jobs/gameday, e.g.:
#
#       nomad var put nomad/jobs/gameday admin_init_pw='...' cloud_token='gd_...'
#
#     cloud_token is the API token this site uses to push results to the
#     cloud instance; omit it if the site never pushes.

variable "hostname" {
  type    = string
  default = "gameday.lan"
}

variable "image" {
  type    = string
  default = "ghcr.io/gizmo-platform/gameday:latest"
}

job "gameday" {
  datacenters = ["dc1"]
  type        = "service"

  group "gameday" {
    # SQLite is a single-writer file database: run exactly one instance.
    count = 1

    network {
      mode = "bridge"
      port "http" {
        to = 8080
      }
    }

    volume "data" {
      type      = "host"
      source    = "gameday-data"
      read_only = false
    }

    service {
      name     = "gameday"
      provider = "nomad"
      port     = "http"

      # Onsite networks are usually plain HTTP with no public DNS, so this
      # routes on the `web` entrypoint without TLS. The match clock's
      # websocket (/ui/events) and the video plates pass through unchanged.
      tags = [
        "traefik.enable=true",
        "traefik.http.routers.gameday.rule=Host(`${var.hostname}`)",
        "traefik.http.routers.gameday.entrypoints=web",
      ]

      # The landing page is public and renders without a login.
      check {
        type     = "http"
        path     = "/ui"
        interval = "15s"
        timeout  = "3s"
      }
    }

    task "gameday" {
      driver = "docker"

      config {
        image = var.image
        args  = ["onsite", "serve"]
        ports = ["http"]
      }

      volume_mount {
        volume      = "data"
        destination = "/data"
      }

      env {
        GAMEDAY_PORT      = "8080"
        GAMEDAY_ONSITE_DB = "/data/gameday.db"
        LOG_LEVEL         = "INFO"

        # Behind Traefik the container can't see the address other machines
        # use, so advertise the routed name. The port must be explicit, or
        # the landing page appends the container's listen port (8080).
        GAMEDAY_ADVERTISE_ADDR = "${var.hostname}:80"

        # Optional modules to load in addition to the required ones.
        GAMEDAY_MODULES = "best"
      }

      template {
        destination = "secrets/gameday.env"
        env         = true
        data        = <<-EOT
          {{- with nomadVar "nomad/jobs/gameday" }}
          GAMEDAY_ADMIN_INIT_PW={{ .admin_init_pw }}
          {{- if .cloud_token }}
          GAMEDAY_CLOUD_TOKEN={{ .cloud_token }}
          {{- end }}
          {{- end }}
        EOT
      }

      resources {
        cpu    = 500
        memory = 256
      }
    }
  }
}
