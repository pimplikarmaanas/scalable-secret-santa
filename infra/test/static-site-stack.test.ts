import * as cdk from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { StaticSiteStack } from '../lib/static-site-stack';

const template = Template.fromStack(new StaticSiteStack(new cdk.App(), 'TestStaticSite'));

test('site bucket blocks all public access', () => {
  template.hasResourceProperties('AWS::S3::Bucket', {
    PublicAccessBlockConfiguration: {
      BlockPublicAcls: true,
      BlockPublicPolicy: true,
      IgnorePublicAcls: true,
      RestrictPublicBuckets: true,
    },
  });
});

test('CloudFront reads the bucket through Origin Access Control', () => {
  template.resourceCountIs('AWS::CloudFront::OriginAccessControl', 1);
  template.hasResourceProperties('AWS::S3::BucketPolicy', {
    PolicyDocument: {
      Statement: Match.arrayWith([
        Match.objectLike({
          Action: 's3:GetObject',
          Principal: { Service: 'cloudfront.amazonaws.com' },
        }),
      ]),
    },
  });
});

test('custom domain attaches aliases and the us-east-1 certificate', () => {
  const certificateArn = 'arn:aws:acm:us-east-1:123456789012:certificate/test';
  const withDomain = Template.fromStack(
    new StaticSiteStack(new cdk.App(), 'TestDomainSite', {
      customDomain: { domainNames: ['example.com', 'www.example.com'], certificateArn },
    }),
  );
  withDomain.hasResourceProperties('AWS::CloudFront::Distribution', {
    DistributionConfig: Match.objectLike({
      Aliases: ['example.com', 'www.example.com'],
      ViewerCertificate: Match.objectLike({ AcmCertificateArn: certificateArn, SslSupportMethod: 'sni-only' }),
    }),
  });
});

test('distribution serves index.html over HTTPS with SPA fallback', () => {
  template.hasResourceProperties('AWS::CloudFront::Distribution', {
    DistributionConfig: Match.objectLike({
      DefaultRootObject: 'index.html',
      DefaultCacheBehavior: Match.objectLike({ ViewerProtocolPolicy: 'redirect-to-https' }),
      CustomErrorResponses: [
        Match.objectLike({ ErrorCode: 403, ResponseCode: 200, ResponsePagePath: '/index.html' }),
        Match.objectLike({ ErrorCode: 404, ResponseCode: 200, ResponsePagePath: '/index.html' }),
      ],
    }),
  });
});
