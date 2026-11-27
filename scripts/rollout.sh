#!/bin/sh
# Rolls an image out to the portal: the Cloud Run service gcalm-web, every
# Cloud Run job gcalm-* (the scheduled jobs) and, when it exists (load
# balancer exposure), the maintenance pages service gcalm-maintenance.
#
#   scripts/rollout.sh IMAGE REGION [PROJECT]
#
# Used by the GitLab pipeline (deploy job) and by hand (gcloud authenticated).
# Terraform creates the service and the jobs and then ignores image changes:
# rolling back = rolling out the previous image.
set -eu
image="${1:?usage: rollout.sh IMAGE REGION [PROJECT]}"
region="${2:?usage: rollout.sh IMAGE REGION [PROJECT]}"
project="${3:-${CLOUDSDK_CORE_PROJECT:-$(gcloud config get-value project 2>/dev/null)}}"

echo "Rolling out $image to $project / $region"
gcloud run services update gcalm-web --image="$image" --region="$region" --project="$project" --quiet
jobs=$(gcloud run jobs list --region="$region" --project="$project" \
  --filter='metadata.name ~ ^gcalm-' --format='value(metadata.name)')
for job in $jobs; do
  gcloud run jobs update "$job" --image="$image" --region="$region" --project="$project" --quiet
done
# Maintenance pages: same image (APP_MODE=maintenance), kept current so the
# service is ready whenever a domain is switched to it.
maintenance=""
if gcloud run services describe gcalm-maintenance --region="$region" --project="$project" \
  --format='value(metadata.name)' >/dev/null 2>&1; then
  gcloud run services update gcalm-maintenance --image="$image" --region="$region" --project="$project" --quiet
  maintenance=", gcalm-maintenance"
fi
echo "Done: gcalm-web$maintenance and $(echo "$jobs" | wc -w | tr -d ' ') job(s)."
