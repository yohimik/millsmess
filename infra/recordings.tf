# Only Classroom receives the recording configuration. The bootstrap state
# owns the private buckets, API topics and non-exportable regional RSA keys.
variable "classroom_recording_encryption" {
  type        = bool
  default     = false
  description = "Wrap new Classroom recordings and history with regional KMS keys before upload."
}

data "google_kms_crypto_key_version" "classroom" {
  for_each   = var.game == "classroom" && var.classroom_recording_encryption ? local.regions : {}
  crypto_key = "projects/${var.project_id}/locations/${each.value.region}/keyRings/classroom-recordings/cryptoKeys/archive"
  version    = 1
}

locals {
  classroom_recordings = {
    for id in keys(local.regions) : id => {
      config = jsonencode(merge({
        enabled        = true
        driver         = "gcs"
        bucket         = "${var.project_id}-classroom-recordings-${id}"
        eventTopic     = "classroom.mme.${id}.recordings"
        encryption     = var.classroom_recording_encryption
        path           = "/{roomid}/{sessionid}/{userid}/{playerid}-{startTime}.{container}"
        audio          = { codec = "opus", container = "ogg" }
        video          = { codec = "vp8", container = "ivf" }
        segmentSeconds = 60
        packetQueue    = 1024
        uploadQueue    = 16
        workers        = 1
        ffmpeg = {
          binary         = "ffmpeg"
          container      = "mp4"
          videoCodec     = "libx264"
          audioCodec     = "aac"
          blackFrameRate = 15
          width          = 320
          height         = 240
        }
      }, var.classroom_recording_encryption ? { wrapKey = "/recording-public.pem" } : {}))
    } if var.game == "classroom"
  }
}
