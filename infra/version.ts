// Dispat also sets DISPAT_NEW_VERSION during manual script runs. Only a
// release build or publish should select the version from the release plan.
export function imageVersion(env: NodeJS.ProcessEnv = process.env) {
  const release = env.DISPAT_STAGE === 'build' || env.DISPAT_STAGE === 'publish';
  return env.TF_VAR_image_version || (release && env.DISPAT_NEW_VERSION && 'v' + env.DISPAT_NEW_VERSION) || '1.0.0-rc.1';
}
