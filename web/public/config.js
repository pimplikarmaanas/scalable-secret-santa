// Settings for the built site, loaded before the app (not bundled, so they can
// change without a rebuild).
// apiUrl: the BackendStack ApiUrl output; switch it to https://api.flockmas.xyz
//   once that custom domain is set up.
// googleClientId: the same OAuth web client as googleClientId in
//   infra/cdk.json. Not a secret: Google only accepts it on the sites listed
//   under "Authorized JavaScript origins" in Google Cloud Console.
window.FLOCKMAS = {
  apiUrl: 'https://959vz59txl.execute-api.us-east-2.amazonaws.com',
  googleClientId: '535824273539-uh1d9n3d6ooahf13c269qbvtoia6a48n.apps.googleusercontent.com',
};
