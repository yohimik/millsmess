# Only Classroom receives the recording configuration. The bootstrap state
# owns the private buckets, API topics and non-exportable regional RSA keys.
data "google_kms_crypto_key_version" "classroom" {
  for_each   = var.game == "classroom" ? local.regions : {}
  crypto_key = "projects/${var.project_id}/locations/${each.value.region}/keyRings/classroom-recordings/cryptoKeys/archive"
  version    = 1
}

locals {
  classroom_recordings = {
    for id, key in data.google_kms_crypto_key_version.classroom : id => {
      public_key = key.public_key[0].pem
      config = jsonencode({
        enabled        = true
        driver         = "gcs"
        bucket         = "${var.project_id}-classroom-recordings-${id}"
        eventTopic     = "classroom.mme.${id}.recordings"
        wrapKey        = "/recording-public.pem"
        path           = "/{roomid}/{sessionid}/{userid}/{playerid}-{startTime}.{container}"
        audio          = { codec = "opus", container = "ogg" }
        video          = { codec = "vp8", container = "ivf" }
        segmentSeconds = 60
        packetQueue    = 1024
        uploadQueue    = 16
        workers        = 1
        ffmpeg = {
          binary     = "ffmpeg"
          container  = "mp4"
          videoCodec = "libx264"
          audioCodec = "aac"
          width      = 320
          height     = 240
        }
      })
    }
  }
}
