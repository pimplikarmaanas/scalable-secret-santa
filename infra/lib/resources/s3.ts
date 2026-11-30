import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as cloudfront from 'aws-cdk-lib/aws-cloudfront';
import * as s3 from 'aws-cdk-lib/aws-s3';
import * as s3deploy from 'aws-cdk-lib/aws-s3-deployment';

export function createSiteBucket(scope: Construct): s3.Bucket {
  return new s3.Bucket(scope, 'SiteBucket', {
    blockPublicAccess: s3.BlockPublicAccess.BLOCK_ALL,
    encryption: s3.BucketEncryption.S3_MANAGED,
    enforceSSL: true,
    removalPolicy: cdk.RemovalPolicy.DESTROY,
    autoDeleteObjects: true,
  });
}

// Key prefixes, matching backend/internal/video. Originals land in uploads/
// (which triggers the transcoder); converted MP4s go to videos/.
export const VIDEO_UPLOAD_PREFIX = 'uploads/';
export const VIDEO_OUTPUT_PREFIX = 'videos/';

export interface VideoBucketOptions {
  readonly allowedOrigins: string[];
  readonly expireAfter: cdk.Duration;
  // Originals are deleted once converted; this catches any left behind
  // (an upload whose conversion kept failing, say).
  readonly uploadsExpireAfter: cdk.Duration;
}

export function createVideoBucket(scope: Construct, options: VideoBucketOptions): s3.Bucket {
  return new s3.Bucket(scope, 'VideoBucket', {
    blockPublicAccess: s3.BlockPublicAccess.BLOCK_ALL,
    encryption: s3.BucketEncryption.S3_MANAGED,
    enforceSSL: true,
    removalPolicy: cdk.RemovalPolicy.RETAIN,
    cors: [
      {
        allowedMethods: [s3.HttpMethods.POST],
        allowedOrigins: options.allowedOrigins,
        allowedHeaders: ['*'],
        maxAge: cdk.Duration.days(1).toSeconds(),
      },
    ],
    lifecycleRules: [
      { expiration: options.expireAfter, abortIncompleteMultipartUploadAfter: cdk.Duration.days(1) },
      // When rules overlap, S3 applies the earliest expiration.
      { id: 'ExpireOriginals', prefix: VIDEO_UPLOAD_PREFIX, expiration: options.uploadsExpireAfter },
    ],
  });
}

export interface DeploySiteOptions {
  readonly bucket: s3.IBucket;
  readonly distribution: cloudfront.IDistribution;
  readonly siteDir: string;
}

export function deploySite(scope: Construct, options: DeploySiteOptions): s3deploy.BucketDeployment {
  return new s3deploy.BucketDeployment(scope, 'DeploySite', {
    sources: [s3deploy.Source.asset(options.siteDir)],
    destinationBucket: options.bucket,
    distribution: options.distribution,
    distributionPaths: ['/*'],
  });
}
