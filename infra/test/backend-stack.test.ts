import * as cdk from 'aws-cdk-lib';
import { Annotations, Match, Template } from 'aws-cdk-lib/assertions';
import { BackendStack, VIDEO_SIGNING_KEY_PARAMETER } from '../lib/backend-stack';

// Skip the Go build: these tests only check the CloudFormation template.
const newApp = () => new cdk.App({ context: { 'aws:cdk:bundling-stacks': [] } });

const origins = ['https://flockmas.xyz', 'https://www.flockmas.xyz'];
const googleClientId = 'test-client.apps.googleusercontent.com';
const template = Template.fromStack(
  new BackendStack(newApp(), 'TestBackend', { allowedOrigins: origins, googleClientId }),
);

test('host routes need a Google ID token; other routes go straight to the Lambda', () => {
  template.hasResourceProperties('AWS::ApiGatewayV2::Authorizer', {
    AuthorizerType: 'JWT',
    IdentitySource: ['$request.header.Authorization'],
    JwtConfiguration: { Issuer: 'https://accounts.google.com', Audience: [googleClientId] },
  });
  for (const routeKey of ['ANY /v1/events', 'ANY /v1/events/{proxy+}']) {
    template.hasResourceProperties('AWS::ApiGatewayV2::Route', { RouteKey: routeKey, AuthorizationType: 'JWT' });
  }
  template.hasResourceProperties('AWS::ApiGatewayV2::Route', {
    RouteKey: 'ANY /v1/{proxy+}',
    AuthorizationType: 'NONE',
  });
  template.resourceCountIs('AWS::ApiGatewayV2::Integration', 1);
});

test('missing Google client ID fails synth', () => {
  const stack = new BackendStack(newApp(), 'TestBackendNoClient', { allowedOrigins: origins, googleClientId: '' });
  Annotations.fromStack(stack).hasError('*', Match.stringLikeRegexp('googleClientId'));
});

test('table uses PK/SK, GSI1, TTL and capped on-demand billing', () => {
  template.hasResourceProperties('AWS::DynamoDB::GlobalTable', {
    BillingMode: 'PAY_PER_REQUEST',
    KeySchema: [
      { AttributeName: 'PK', KeyType: 'HASH' },
      { AttributeName: 'SK', KeyType: 'RANGE' },
    ],
    GlobalSecondaryIndexes: [
      Match.objectLike({
        IndexName: 'GSI1',
        KeySchema: [
          { AttributeName: 'GSI1PK', KeyType: 'HASH' },
          { AttributeName: 'GSI1SK', KeyType: 'RANGE' },
        ],
      }),
    ],
    TimeToLiveSpecification: { AttributeName: 'ttl', Enabled: true },
    Replicas: [
      Match.objectLike({
        DeletionProtectionEnabled: true,
        PointInTimeRecoverySpecification: Match.objectLike({ PointInTimeRecoveryEnabled: true }),
      }),
    ],
    WriteOnDemandThroughputSettings: { MaxWriteRequestUnits: 100 },
  });
});

test('table is kept if the stack is deleted', () => {
  template.hasResource('AWS::DynamoDB::GlobalTable', { DeletionPolicy: 'Retain', UpdateReplacePolicy: 'Retain' });
});

test('API Lambda is Go on arm64 with the table name and a short timeout', () => {
  template.hasResourceProperties('AWS::Lambda::Function', {
    Runtime: 'provided.al2023',
    Handler: 'bootstrap',
    Architectures: ['arm64'],
    Timeout: 10,
    Environment: {
      Variables: Match.objectLike({
        TABLE_NAME: Match.anyValue(),
        VIDEO_BUCKET: Match.anyValue(),
        VIDEO_CDN_DOMAIN: Match.anyValue(),
        VIDEO_KEY_PAIR_ID: Match.anyValue(),
        VIDEO_SIGNING_KEY_PARAM: VIDEO_SIGNING_KEY_PARAMETER,
      }),
    },
  });
});

test('video bucket is private, takes browser POST uploads, and expires videos', () => {
  template.resourceCountIs('AWS::S3::Bucket', 1);
  template.hasResource('AWS::S3::Bucket', {
    DeletionPolicy: 'Retain',
    Properties: Match.objectLike({
      PublicAccessBlockConfiguration: {
        BlockPublicAcls: true,
        BlockPublicPolicy: true,
        IgnorePublicAcls: true,
        RestrictPublicBuckets: true,
      },
      CorsConfiguration: {
        CorsRules: [Match.objectLike({ AllowedMethods: ['POST'], AllowedOrigins: origins })],
      },
      LifecycleConfiguration: {
        Rules: [Match.objectLike({ ExpirationInDays: 60, Status: 'Enabled' })],
      },
    }),
  });
});

test('video CDN serves only signed URLs, through OAC', () => {
  template.resourceCountIs('AWS::CloudFront::PublicKey', 1);
  template.resourceCountIs('AWS::CloudFront::KeyGroup', 1);
  template.resourceCountIs('AWS::CloudFront::OriginAccessControl', 1);
  template.hasResourceProperties('AWS::CloudFront::Distribution', {
    DistributionConfig: Match.objectLike({
      DefaultCacheBehavior: Match.objectLike({
        TrustedKeyGroups: [{ Ref: Match.stringLikeRegexp('VideoKeyGroup') }],
        ViewerProtocolPolicy: 'redirect-to-https',
        AllowedMethods: ['GET', 'HEAD'],
      }),
    }),
  });
});

function allowedActions(): string[] {
  return Object.values(template.findResources('AWS::IAM::Policy')).flatMap((policy) =>
    policy.Properties.PolicyDocument.Statement.filter((s: { Effect: string }) => s.Effect === 'Allow').flatMap(
      (s: { Action: string | string[] }) => [s.Action].flat(),
    ),
  );
}

test('API Lambda can use the table, upload/delete videos, and read the signing key', () => {
  expect(allowedActions()).toEqual(
    expect.arrayContaining([
      'dynamodb:Query',
      'dynamodb:PutItem',
      'dynamodb:ConditionCheckItem',
      's3:PutObject',
      's3:DeleteObject*',
      'ssm:GetParameter',
    ]),
  );
});

test('HTTP API sends /v1/* to the Lambda and allows only the site origins', () => {
  template.hasResourceProperties('AWS::ApiGatewayV2::Api', {
    ProtocolType: 'HTTP',
    CorsConfiguration: Match.objectLike({ AllowOrigins: origins, AllowHeaders: ['Authorization', 'Content-Type'] }),
  });
  template.hasResourceProperties('AWS::ApiGatewayV2::Route', { RouteKey: 'ANY /v1/{proxy+}' });
  template.hasResourceProperties('AWS::ApiGatewayV2::Integration', {
    IntegrationType: 'AWS_PROXY',
    PayloadFormatVersion: '2.0',
  });
});

test('default stage auto-deploys with throttling', () => {
  template.resourceCountIs('AWS::ApiGatewayV2::Stage', 1);
  template.hasResourceProperties('AWS::ApiGatewayV2::Stage', {
    StageName: '$default',
    AutoDeploy: true,
    DefaultRouteSettings: Match.objectLike({ ThrottlingRateLimit: 20, ThrottlingBurstLimit: 50 }),
  });
});

test('no custom domain unless one is given', () => {
  template.resourceCountIs('AWS::ApiGatewayV2::DomainName', 0);
});

test('custom domain maps to the default stage', () => {
  const certificateArn = 'arn:aws:acm:us-east-2:123456789012:certificate/test';
  const withDomain = Template.fromStack(
    new BackendStack(newApp(), 'TestBackendDomain', {
      allowedOrigins: origins,
      googleClientId,
      customDomain: { domainName: 'api.example.com', certificateArn },
    }),
  );
  withDomain.hasResourceProperties('AWS::ApiGatewayV2::DomainName', {
    DomainName: 'api.example.com',
    DomainNameConfigurations: [Match.objectLike({ CertificateArn: certificateArn })],
  });
  withDomain.resourceCountIs('AWS::ApiGatewayV2::ApiMapping', 1);
});
