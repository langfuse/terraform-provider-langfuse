resource "langfuse_organization" "example" {
  name = "My Organization"

  metadata = {
    environment = "production"
  }

  # Deleting an organization waits until Langfuse has purged its deleted projects.
  timeouts {
    delete = "2h"
  }
}
