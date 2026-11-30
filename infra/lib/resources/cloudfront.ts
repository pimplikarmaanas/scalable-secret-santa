import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as acm from 'aws-cdk-lib/aws-certificatemanager';
import * as cloudfront from 'aws-cdk-lib/aws-cloudfront';
import * as origins from 'aws-cdk-lib/aws-cloudfront-origins';
import * as s3 from 'aws-cdk-lib/aws-s3';
import type { SiteDomain } from '../models/stack-props';

export interface VideoDistributionOptions {
  readonly bucket: s3.IBucket;
  readonly signingPublicKeyPem: string;
}

export interface VideoDistributionResources {
  readonly distribution: cloudfront.Distribution;
  readonly signingKey: cloudfront.PublicKey;
}

export function createVideoDistribution(
  scope: Construct,
  options: VideoDistributionOptions,
): VideoDistributionResources {
  const signingKey = new cloudfront.PublicKey(scope, 'VideoSigningKey', {
    encodedKey: options.signingPublicKeyPem,
  });
  const keyGroup = new cloudfront.KeyGroup(scope, 'VideoKeyGroup', { items: [signingKey] });

  const cachePolicy = new cloudfront.CachePolicy(scope, 'VideoCachePolicy', {
    comment: 'Secret Santa videos: cache on the download filename only',
    defaultTtl: cdk.Duration.days(1),
    maxTtl: cdk.Duration.days(365),
    minTtl: cdk.Duration.seconds(1),
    queryStringBehavior: cloudfront.CacheQueryStringBehavior.allowList('response-content-disposition'),
    enableAcceptEncodingGzip: true,
    enableAcceptEncodingBrotli: true,
  });

  const distribution = new cloudfront.Distribution(scope, 'VideoDistribution', {
    comment: 'Secret Santa videos (signed URLs only)',
    defaultBehavior: {
      origin: origins.S3BucketOrigin.withOriginAccessControl(options.bucket),
      viewerProtocolPolicy: cloudfront.ViewerProtocolPolicy.REDIRECT_TO_HTTPS,
      allowedMethods: cloudfront.AllowedMethods.ALLOW_GET_HEAD,
      cachePolicy,
      trustedKeyGroups: [keyGroup],
    },
    priceClass: cloudfront.PriceClass.PRICE_CLASS_100,
  });

  return { distribution, signingKey };
}

export interface SiteDistributionOptions {
  readonly bucket: s3.IBucket;
  readonly customDomain?: SiteDomain;
}

export function createSiteDistribution(scope: Construct, options: SiteDistributionOptions): cloudfront.Distribution {
  const { bucket, customDomain } = options;
  return new cloudfront.Distribution(scope, 'SiteDistribution', {
    defaultBehavior: {
      origin: origins.S3BucketOrigin.withOriginAccessControl(bucket),
      viewerProtocolPolicy: cloudfront.ViewerProtocolPolicy.REDIRECT_TO_HTTPS,
    },
    defaultRootObject: 'index.html',
    errorResponses: [403, 404].map((httpStatus) => ({
      httpStatus,
      responseHttpStatus: 200,
      responsePagePath: '/index.html',
      ttl: cdk.Duration.seconds(10),
    })),
    priceClass: cloudfront.PriceClass.PRICE_CLASS_100,
    ...(customDomain && {
      domainNames: customDomain.domainNames,
      certificate: acm.Certificate.fromCertificateArn(scope, 'SiteCertificate', customDomain.certificateArn),
    }),
  });
}
