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
    deploySite(this, {
      bucket,
      distribution,
      siteDir: props.siteDir ?? path.join(__dirname, '..', '..', 'web'),
    });

    new cdk.CfnOutput(this, 'SiteUrl', { value: `https://${distribution.distributionDomainName}` });
    new cdk.CfnOutput(this, 'CloudFrontDomainName', { value: distribution.distributionDomainName });
    new cdk.CfnOutput(this, 'SiteBucketName', { value: bucket.bucketName });
  }
}
