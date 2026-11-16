import * as path from 'path';
import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as s3 from 'aws-cdk-lib/aws-s3';
import * as s3deploy from 'aws-cdk-lib/aws-s3-deployment';
import * as cloudfront from 'aws-cdk-lib/aws-cloudfront';
import * as origins from 'aws-cdk-lib/aws-cloudfront-origins';
import * as acm from 'aws-cdk-lib/aws-certificatemanager';

export interface StaticSiteStackProps extends cdk.StackProps {
  /** Folder whose contents are uploaded to the site bucket. Defaults to the repo's web/ folder. */
  readonly siteDir?: string;
  /**
   * Custom domain. DNS stays at the registrar (Namecheap), so this only attaches the
   * names and certificate to CloudFront; the DNS records pointing at it are added by hand.
   */
  readonly customDomain?: {
    /** e.g. ['flockmas.xyz', 'www.flockmas.xyz'] */
    readonly domainNames: string[];
    /** ARN of an issued ACM certificate covering domainNames. Must be in us-east-1 (CloudFront requirement). */
    readonly certificateArn: string;
  };
}

/**
 * Static UI hosting: a private S3 bucket served only through CloudFront (Origin Access Control).
 */
export class StaticSiteStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props: StaticSiteStackProps = {}) {
    super(scope, id, props);

    const siteDir = props.siteDir ?? path.join(__dirname, '..', '..', 'web');

    // Private bucket: no public access, HTTPS only. Readable only by the distribution below.
    const bucket = new s3.Bucket(this, 'SiteBucket', {
      blockPublicAccess: s3.BlockPublicAccess.BLOCK_ALL,
      encryption: s3.BucketEncryption.S3_MANAGED,
      enforceSSL: true,
      // The bucket only holds build output, so it's safe to delete with the stack.
      removalPolicy: cdk.RemovalPolicy.DESTROY,
      autoDeleteObjects: true,
    });

    const distribution = new cloudfront.Distribution(this, 'SiteDistribution', {
      defaultBehavior: {
        origin: origins.S3BucketOrigin.withOriginAccessControl(bucket),
        viewerProtocolPolicy: cloudfront.ViewerProtocolPolicy.REDIRECT_TO_HTTPS,
      },
      defaultRootObject: 'index.html',
      // Single-page-app routing: unknown paths fall back to index.html.
      errorResponses: [403, 404].map((httpStatus) => ({
        httpStatus,
        responseHttpStatus: 200,
        responsePagePath: '/index.html',
        ttl: cdk.Duration.seconds(10),
      })),
      // North America + Europe edge locations only (cheapest tier).
      priceClass: cloudfront.PriceClass.PRICE_CLASS_100,
      ...(props.customDomain && {
        domainNames: props.customDomain.domainNames,
        certificate: acm.Certificate.fromCertificateArn(this, 'SiteCertificate', props.customDomain.certificateArn),
      }),
    });

    // Uploads web/ to the bucket on every deploy and invalidates the CloudFront cache.
    new s3deploy.BucketDeployment(this, 'DeploySite', {
      sources: [s3deploy.Source.asset(siteDir)],
      destinationBucket: bucket,
      distribution,
      distributionPaths: ['/*'],
    });

    new cdk.CfnOutput(this, 'SiteUrl', { value: `https://${distribution.distributionDomainName}` });
    // Target for the registrar's ALIAS/CNAME records.
    new cdk.CfnOutput(this, 'CloudFrontDomainName', { value: distribution.distributionDomainName });
    new cdk.CfnOutput(this, 'SiteBucketName', { value: bucket.bucketName });
  }
}
