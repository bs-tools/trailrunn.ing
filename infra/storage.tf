# Trip report photos. The app serves them itself, at /photos/<id>/<size>.jpg,
# so the bucket isn't public: only the service account can read and write
# it. us-west1 is in Cloud Storage's always free tier (5 GB).
resource "google_storage_bucket" "photos" {
  name                        = "${var.project}-trip-photos"
  location                    = upper(var.region)
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  depends_on = [google_project_service.services]
}

# The service stores, reads and deletes photos.
resource "google_storage_bucket_iam_member" "run_photos" {
  bucket = google_storage_bucket.photos.name
  role   = "roles/storage.objectUser"
  member = google_service_account.run.member
}

# A cache of the elevation tiles downloaded from the AWS Terrain Tiles
# dataset, as the file system of Cloud Run instances and job executions
# doesn't outlive them. Only the service's and the import job's service
# accounts can read and write it.
resource "google_storage_bucket" "dem" {
  name                        = "${var.project}-dem-tiles"
  location                    = upper(var.region)
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  depends_on = [google_project_service.services]
}

# The service and the import job read and add tiles.
resource "google_storage_bucket_iam_member" "run_dem" {
  bucket = google_storage_bucket.dem.name
  role   = "roles/storage.objectUser"
  member = google_service_account.run.member
}

resource "google_storage_bucket_iam_member" "import_dem" {
  bucket = google_storage_bucket.dem.name
  role   = "roles/storage.objectUser"
  member = google_service_account.import.member
}

# Activities' streams and Strava's raw responses about them, which are
# written once, read whole and never queried, so they cost much less here
# than in the database: tens of kilobytes an activity, within the free
# tier's 5 GB, with an upload for each synced activity and a download for
# each view of one. Only the service account can read and write them.
resource "google_storage_bucket" "activity_data" {
  name                        = "${var.project}-activity-data"
  location                    = upper(var.region)
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  depends_on = [google_project_service.services]
}

# The service stores, reads and deletes activity data.
resource "google_storage_bucket_iam_member" "run_activity_data" {
  bucket = google_storage_bucket.activity_data.name
  role   = "roles/storage.objectUser"
  member = google_service_account.run.member
}

# The cache of Strava segments, for segment downloads and routes made from
# segments. A segment is a gzipped file of tens of kilobytes. Strava's API
# policy allows caching its data for at most seven days, so objects are
# deleted after six, as Cloud Storage applies lifecycle rules up to a day
# late; the service also fetches segments older than six days again. Only
# the service account can read and write it.
resource "google_storage_bucket" "strava_segments" {
  name                        = "${var.project}-strava-segments"
  location                    = upper(var.region)
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  lifecycle_rule {
    condition {
      age = 6
    }
    action {
      type = "Delete"
    }
  }

  depends_on = [google_project_service.services]
}

# The service caches, reads and deletes segments.
resource "google_storage_bucket_iam_member" "run_strava_segments" {
  bucket = google_storage_bucket.strava_segments.name
  role   = "roles/storage.objectUser"
  member = google_service_account.run.member
}

# The cache of rendered calendar feeds, so the apps polling them, like Home
# Assistant every 15 minutes, don't wake the database, which Neon only
# suspends after 5 idle minutes: about 33 compute-hours a month otherwise,
# a third of the free plan's. It also holds the schema marker, the last
# migration applied, so new instances start without connecting to the
# database. Feeds are tens of kilobytes, under hashes of their tokens, and
# polling them is within the free tier's 50,000 reads and 5,000 writes a
# month. Only the service account can read and write it.
resource "google_storage_bucket" "cache" {
  name                        = "${var.project}-cache"
  location                    = upper(var.region)
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  # Feeds are rendered again every day, so ones no longer polled, and
  # invalidated ones, are deleted after a few. Not the schema marker, which
  # would only cost a migration check, but has no reason to go.
  lifecycle_rule {
    condition {
      age            = 3
      matches_prefix = ["calendar-feeds/"]
    }
    action {
      type = "Delete"
    }
  }

  depends_on = [google_project_service.services]
}

# The service caches, reads and invalidates feeds, and reads and writes the
# schema marker.
resource "google_storage_bucket_iam_member" "run_cache" {
  bucket = google_storage_bucket.cache.name
  role   = "roles/storage.objectUser"
  member = google_service_account.run.member
}
