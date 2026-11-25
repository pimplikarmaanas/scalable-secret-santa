import * as fs from 'fs';
import * as path from 'path';
import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import type { StaticSiteStackProps } from './models/stack-props';
import { createSiteDistribution } from './resources/cloudfront';
import { createSiteBucket, deploySite } from './resources/s3';

export class StaticSiteStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props: StaticSiteStackProps = {}) {
    super(scope, id, props);

    const bucket = createSiteBucket(this);
    const distribution = createSiteDistribution(this, { bucket, customDomain: props.customDomain });
    // The site is the Vite build of web/. Deploying the source folder by mistake
    // would publish an index.html that loads /src/main.tsx and shows nothing.
    const siteDir = props.siteDir ?? path.join(__dirname, '..', '..', 'web', 'dist');
    if (fs.existsSync(path.join(siteDir, 'index.html'))) {
      deploySite(this, { bucket, distribution, siteDir });
    } else {
      cdk.Annotations.of(this).addError(`No site build in ${siteDir}. Run "npm ci && npm run build" in web/ first.`);
    }

    new cdk.CfnOutput(this, 'SiteUrl', { value: `https://${distribution.distributionDomainName}` });
    new cdk.CfnOutput(this, 'CloudFrontDomainName', { value: distribution.distributionDomainName });
    new cdk.CfnOutput(this, 'SiteBucketName', { value: bucket.bucketName });
  }
}
