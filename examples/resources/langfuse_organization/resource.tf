resource "langfuse_organization" "example" {
  name = "My Organization"

  metadata = {
    environment = "production"
  }

  # Deleting an organization waits until Langfuse has purged its deleted
  # projects. With default worker settings that is about 10 minutes per project.
  timeouts {
    delete = "2h"
  }
}
