import * as cdk from 'aws-cdk-lib';
import { Annotations, Match, Template } from 'aws-cdk-lib/assertions';
import { BackendStack, VIDEO_SIGNING_KEY_PARAMETER } from '../lib/backend-stack';

// Skip the Go build: these tests only check the CloudFormation template.
const newApp = () => new cdk.App({ context: { 'aws:cdk:bundling-stacks': [] } });

const origins = ['https://flockmas.xyz', 'https://www.flockmas.xyz'];
const googleClientId = 'test-client.apps.googleusercontent.com';
const baseProps = { allowedOrigins: origins, googleClientId, siteUrl: 'https://flockmas.xyz', emailDomain: 'flockmas.xyz' };
const template = Template.fromStack(new BackendStack(newApp(), 'TestBackend', baseProps));

test('/v1 routes per method; sign-in is checked in the Lambda, not by an authorizer', () => {
  template.resourceCountIs('AWS::ApiGatewayV2::Authorizer', 0);
  for (const method of ['GET', 'POST', 'PATCH', 'DELETE']) {
    template.hasResourceProperties('AWS::ApiGatewayV2::Route', {
      RouteKey: `${method} /v1/{proxy+}`,
      AuthorizationType: 'NONE',
    });
  }
  template.resourceCountIs('AWS::ApiGatewayV2::Integration', 1);
});

test('no ANY or OPTIONS route, so API Gateway answers CORS preflights itself', () => {
  const keys = Object.values(template.findResources('AWS::ApiGatewayV2::Route')).map(
    (r) => r.Properties.RouteKey as string,
  );
  expect(keys.filter((k) => k.startsWith('ANY ') || k.startsWith('OPTIONS '))).toEqual([]);
});

test('missing Google client ID fails synth', () => {
  const stack = new BackendStack(newApp(), 'TestBackendNoClient', { ...baseProps, googleClientId: '' });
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
        JOBS_QUEUE_URL: Match.anyValue(),
        GOOGLE_CLIENT_ID: googleClientId,
        SITE_URL: 'https://flockmas.xyz',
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
  template.hasResourceProperties('AWS::ApiGatewayV2::Route', { RouteKey: 'GET /v1/{proxy+}' });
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
      ...baseProps,
      customDomain: { domainName: 'api.example.com', certificateArn },
    }),
  );
  withDomain.hasResourceProperties('AWS::ApiGatewayV2::DomainName', {
    DomainName: 'api.example.com',
    DomainNameConfigurations: [Match.objectLike({ CertificateArn: certificateArn })],
  });
  withDomain.resourceCountIs('AWS::ApiGatewayV2::ApiMapping', 1);
});

test('jobs queue retries a job 3 receives, then keeps it 14 days in the dead-letter queue', () => {
  template.resourceCountIs('AWS::SQS::Queue', 2);
  template.hasResourceProperties('AWS::SQS::Queue', {
    VisibilityTimeout: 360, // 6x the worker's 60 s timeout
    SqsManagedSseEnabled: true,
    RedrivePolicy: { deadLetterTargetArn: Match.anyValue(), maxReceiveCount: 3 },
  });
  template.hasResourceProperties('AWS::SQS::Queue', {
    MessageRetentionPeriod: 14 * 24 * 60 * 60,
    SqsManagedSseEnabled: true,
  });
});

test('an alarm fires when anything reaches the dead-letter queue', () => {
  template.hasResourceProperties('AWS::CloudWatch::Alarm', {
    MetricName: 'ApproximateNumberOfMessagesVisible',
    Namespace: 'AWS/SQS',
    Threshold: 1,
    ComparisonOperator: 'GreaterThanOrEqualToThreshold',
    AlarmActions: [{ Ref: Match.stringLikeRegexp('AlarmTopic') }],
  });
  template.resourceCountIs('AWS::SNS::Subscription', 0);
  const withEmail = Template.fromStack(new BackendStack(newApp(), 'TestBackendAlarm', { ...baseProps, alarmEmail: 'ops@example.com' }));
  withEmail.hasResourceProperties('AWS::SNS::Subscription', { Protocol: 'email', Endpoint: 'ops@example.com' });
});

test('worker reads the queue in small batches, reports single failures, and stays under the SES rate', () => {
  template.hasResourceProperties('AWS::Lambda::Function', {
    Handler: 'bootstrap',
    Timeout: 60,
    Environment: {
      Variables: Match.objectLike({
        TABLE_NAME: Match.anyValue(),
        FROM_ADDRESS: 'Flockmas <noreply@flockmas.xyz>',
        SITE_URL: 'https://flockmas.xyz',
        SEND_GAP_MS: '2000',
        SES_CONFIGURATION_SET: Match.anyValue(),
      }),
    },
  });
  template.hasResourceProperties('AWS::Lambda::EventSourceMapping', {
    BatchSize: 5,
    FunctionResponseTypes: ['ReportBatchItemFailures'],
    ScalingConfig: { MaximumConcurrency: 2 },
  });
});

test('API can queue jobs and the worker can send email', () => {
  expect(allowedActions()).toEqual(expect.arrayContaining(['sqs:SendMessage', 'ses:SendEmail', 'sqs:DeleteMessage']));
  template.hasResourceProperties('AWS::IAM::Policy', {
    PolicyDocument: {
      Statement: Match.arrayWith([
        Match.objectLike({
          Action: 'ses:SendEmail',
          Resource: Match.arrayWith([
            { 'Fn::Join': ['', Match.arrayWith([Match.stringLikeRegexp(':identity/\\*$')])] },
          ]),
        }),
      ]),
    },
  });
});

test('bounces, complaints and rejects go from a configuration set to an SNS topic SES may publish to', () => {
  template.hasResourceProperties('AWS::SES::ConfigurationSet', {
    SuppressionOptions: { SuppressedReasons: ['BOUNCE', 'COMPLAINT'] },
  });
  template.hasResourceProperties('AWS::SES::ConfigurationSetEventDestination', {
    EventDestination: Match.objectLike({
      Enabled: true,
      MatchingEventTypes: ['bounce', 'complaint', 'reject'],
      SnsDestination: { TopicARN: { Ref: Match.stringLikeRegexp('EmailEventsTopic') } },
    }),
  });
  template.hasResourceProperties('AWS::SNS::TopicPolicy', {
    PolicyDocument: {
      Statement: Match.arrayWith([
        Match.objectLike({ Action: 'sns:Publish', Principal: { Service: 'ses.amazonaws.com' } }),
      ]),
    },
  });
  const withEmail = Template.fromStack(new BackendStack(newApp(), 'TestBackendEmailEvents', { ...baseProps, alarmEmail: 'ops@example.com' }));
  withEmail.resourceCountIs('AWS::SNS::Subscription', 2); // DLQ alarm + email events
});

test('worker may send through the configuration set', () => {
  template.hasResourceProperties('AWS::IAM::Policy', {
    PolicyDocument: {
      Statement: Match.arrayWith([
        Match.objectLike({
          Action: 'ses:SendEmail',
          Resource: Match.arrayWith([
            { 'Fn::Join': ['', Match.arrayWith([Match.stringLikeRegexp(':configuration-set/$')])] },
          ]),
        }),
      ]),
    },
  });
});
