if (process.env.MILLSMESS_DEPLOY !== 'millsmess') {
  throw Error('Set MILLSMESS_DEPLOY=millsmess only for an authorized release to Google Cloud');
}
