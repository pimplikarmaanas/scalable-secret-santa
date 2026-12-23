import * as cdk from 'aws-cdk-lib';
import { Annotations, Match, Template } from 'aws-cdk-lib/assertions';
import { BackendStack, VIDEO_SIGNING_KEY_PARAMETER } from '../lib/backend-stack';

const newApp = () => new cdk.App({ context: { 'aws:cdk:bundling-stacks': [] } });

const origins = ['https://flockmas.xyz', 'https://www.flockmas.xyz'];
const googleClientId = 'test-client.apps.googleusercontent.com';
const baseProps = { allowedOrigins: origins, googleClientId, siteUrl: 'https://flockmas.xyz', emailDomain: 'flockmas.xyz' };
const template = Template.fromStack(new BackendStack(newApp(), 'TestBackend', baseProps));

test('/v1 routes per method; sign-in is checked in the Lambda, not by an authorizer', () => {
  template.resourceCountIs('AWS::ApiGatewayV2::Authorizer', 0);
  for (const method of ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']) {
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
    WriteOnDemandThroughputSettings: { MaxWriteRequestUnits: 1000 },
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
        Rules: [
          Match.objectLike({ ExpirationInDays: 60, Status: 'Enabled' }),
          Match.objectLike({ Id: 'ExpireOriginals', Prefix: 'uploads/', ExpirationInDays: 2, Status: 'Enabled' }),
          Match.objectLike({ Id: 'ExpireSupercutParts', Prefix: 'supercut-parts/', ExpirationInDays: 2, Status: 'Enabled' }),
        ],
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
        CachePolicyId: { Ref: Match.stringLikeRegexp('VideoCachePolicy') },
      }),
    }),
  });
});

test('video CDN forwards only the download filename to S3', () => {
  template.hasResourceProperties('AWS::CloudFront::CachePolicy', {
    CachePolicyConfig: Match.objectLike({
      ParametersInCacheKeyAndForwardedToOrigin: Match.objectLike({
        QueryStringsConfig: { QueryStringBehavior: 'whitelist', QueryStrings: ['response-content-disposition'] },
        HeadersConfig: { HeaderBehavior: 'none' },
        CookiesConfig: { CookieBehavior: 'none' },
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
    CorsConfiguration: Match.objectLike({
      AllowOrigins: origins,
      AllowHeaders: ['Authorization', 'Content-Type'],
      AllowMethods: ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'],
    }),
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
    DefaultRouteSettings: Match.objectLike({ ThrottlingRateLimit: 200, ThrottlingBurstLimit: 400 }),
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
  template.resourceCountIs('AWS::SQS::Queue', 6);
  template.hasResourceProperties('AWS::SQS::Queue', {
    VisibilityTimeout: 360,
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

test('a monthly cost budget emails the alarm address, only when there is one', () => {
  template.resourceCountIs('AWS::Budgets::Budget', 0);
  const withEmail = Template.fromStack(new BackendStack(newApp(), 'TestBackendBudget', { ...baseProps, alarmEmail: 'ops@example.com', monthlyBudgetUsd: 40 }));
  const alert = (type: string, threshold: number) => ({
    Notification: { NotificationType: type, ComparisonOperator: 'GREATER_THAN', Threshold: threshold, ThresholdType: 'PERCENTAGE' },
    Subscribers: [{ SubscriptionType: 'EMAIL', Address: 'ops@example.com' }],
  });
  withEmail.hasResourceProperties('AWS::Budgets::Budget', {
    Budget: Match.objectLike({ BudgetType: 'COST', TimeUnit: 'MONTHLY', BudgetLimit: { Amount: 40, Unit: 'USD' } }),
    NotificationsWithSubscribers: [alert('ACTUAL', 80), alert('FORECASTED', 100)],
  });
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

test('worker and transcode Lambdas can queue jobs (video failure emails and upload checks)', () => {
  for (const fn of ['WorkerFunction', 'TranscodeFunction']) {
    template.hasResourceProperties('AWS::Lambda::Function', {
      Role: { 'Fn::GetAtt': [Match.stringLikeRegexp(`^${fn}ServiceRole`), 'Arn'] },
      Environment: { Variables: Match.objectLike({ JOBS_QUEUE_URL: { Ref: Match.stringLikeRegexp('^JobsQueue') } }) },
    });
    template.hasResourceProperties('AWS::IAM::Policy', {
      Roles: [{ Ref: Match.stringLikeRegexp(`^${fn}ServiceRole`) }],
      PolicyDocument: {
        Statement: Match.arrayWith([
          Match.objectLike({
            Action: Match.arrayWith(['sqs:SendMessage']),
            Resource: { 'Fn::GetAtt': [Match.stringLikeRegexp('^JobsQueue'), 'Arn'] },
          }),
        ]),
      },
    });
  }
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
  withEmail.resourceCountIs('AWS::SNS::Subscription', 2);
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

function logicalIds(type: string): string[] {
  return Object.keys(template.findResources(type));
}

test('existing email-queue resources keep their logical IDs, so deploying does not replace them', () => {
  for (const [type, prefix] of [
    ['AWS::SQS::Queue', 'JobsQueue'],
    ['AWS::SQS::Queue', 'JobsDeadLetterQueue'],
    ['AWS::SNS::Topic', 'AlarmTopic'],
    ['AWS::CloudWatch::Alarm', 'JobsDeadLetterAlarm'],
  ]) {
    expect(logicalIds(type).some((id) => id.startsWith(prefix) && id.length === prefix.length + 8)).toBe(true);
  }
  template.resourceCountIs('AWS::SNS::Topic', 2);
});

test('new uploads in uploads/ are reported to the video uploads queue', () => {
  template.hasResourceProperties('Custom::S3BucketNotifications', {
    NotificationConfiguration: {
      QueueConfigurations: [
        {
          Events: ['s3:ObjectCreated:*'],
          Filter: { Key: { FilterRules: [{ Name: 'prefix', Value: 'uploads/' }] } },
          QueueArn: { 'Fn::GetAtt': [Match.stringLikeRegexp('^VideoUploadsQueue'), 'Arn'] },
        },
      ],
    },
  });
  template.hasResourceProperties('AWS::SQS::QueuePolicy', {
    PolicyDocument: {
      Statement: Match.arrayWith([
        Match.objectLike({ Principal: { Service: 's3.amazonaws.com' }, Action: Match.arrayWith(['sqs:SendMessage']) }),
      ]),
    },
  });
});

test('video uploads queue waits 6x the transcode timeout and alarms on its dead-letter queue', () => {
  template.hasResourceProperties('AWS::SQS::Queue', {
    VisibilityTimeout: 5400,
    RedrivePolicy: { deadLetterTargetArn: { 'Fn::GetAtt': [Match.stringLikeRegexp('^VideoUploadsDeadLetterQueue'), 'Arn'] }, maxReceiveCount: 3 },
  });
  template.resourceCountIs('AWS::CloudWatch::Alarm', 3);
  template.hasResourceProperties('AWS::CloudWatch::Alarm', {
    AlarmDescription: Match.stringLikeRegexp('video upload'),
    AlarmActions: [{ Ref: Match.stringLikeRegexp('^AlarmTopic') }],
  });
});

test('transcode Lambda has ffmpeg, room to work, and converts one video at a time, two at most', () => {
  template.hasResourceProperties('AWS::Lambda::LayerVersion', {
    CompatibleArchitectures: ['arm64'],
    CompatibleRuntimes: ['provided.al2023'],
    Description: Match.stringLikeRegexp('ffmpeg 7.0.2'),
  });
  template.hasResourceProperties('AWS::Lambda::Function', {
    Runtime: 'provided.al2023',
    Architectures: ['arm64'],
    Timeout: 900,
    MemorySize: 3008,
    EphemeralStorage: { Size: 2048 },
    Layers: [{ Ref: Match.stringLikeRegexp('^FfmpegLayer') }],
    Environment: { Variables: { TABLE_NAME: Match.anyValue(), VIDEO_BUCKET: Match.anyValue() } },
  });
  template.hasResourceProperties('AWS::Lambda::EventSourceMapping', {
    EventSourceArn: { 'Fn::GetAtt': [Match.stringLikeRegexp('^VideoUploadsQueue'), 'Arn'] },
    BatchSize: 1,
    FunctionResponseTypes: ['ReportBatchItemFailures'],
    ScalingConfig: { MaximumConcurrency: 10 },
  });
});

test('transcode Lambda reads originals and writes MP4s only under their own prefixes', () => {
  const policies = Object.entries(template.findResources('AWS::IAM::Policy')).filter(([id]) => id.startsWith('TranscodeFunction'));
  expect(policies).toHaveLength(1);
  const statements = policies[0][1].Properties.PolicyDocument.Statement as { Action: string | string[]; Resource: unknown }[];
  const s3Resources = (prefixAction: string) =>
    JSON.stringify(statements.filter((s) => [s.Action].flat().some((a) => a.startsWith(prefixAction))).map((s) => s.Resource));
  expect(s3Resources('s3:GetObject')).toContain('/uploads/*');
  expect(s3Resources('s3:GetObject')).not.toContain('/videos/*');
  expect(s3Resources('s3:PutObject')).toContain('/videos/*');
  expect(s3Resources('s3:PutObject')).not.toContain('/uploads/*');
  expect(s3Resources('s3:DeleteObject')).toContain('/uploads/*');
  expect(s3Resources('s3:DeleteObject')).toContain('/videos/*');
});

test('supercut Lambda has ffmpeg and 10 GB of disk, and its queue waits 6x its timeout and alarms', () => {
  template.hasResourceProperties('AWS::Lambda::Function', {
    Description: Match.stringLikeRegexp('supercut'),
    Timeout: 900,
    MemorySize: 3008,
    EphemeralStorage: { Size: 10240 },
    Layers: [{ Ref: Match.stringLikeRegexp('^FfmpegLayer') }],
    Environment: {
      Variables: {
        TABLE_NAME: Match.anyValue(), VIDEO_BUCKET: Match.anyValue(),
        SUPERCUT_QUEUE_URL: { Ref: Match.stringLikeRegexp('^SupercutQueue') }, JOBS_QUEUE_URL: { Ref: Match.stringLikeRegexp('^JobsQueue') },
      },
    },
  });
  template.resourceCountIs('AWS::Lambda::LayerVersion', 1);
  template.hasResourceProperties('AWS::Lambda::EventSourceMapping', {
    EventSourceArn: { 'Fn::GetAtt': [Match.stringLikeRegexp('^SupercutQueue'), 'Arn'] },
    BatchSize: 1,
    FunctionResponseTypes: ['ReportBatchItemFailures'],
    ScalingConfig: { MaximumConcurrency: 5 },
  });
  // 3 tries 20 min apart fit inside the 2 h after which a build counts as stuck.
  template.hasResourceProperties('AWS::SQS::Queue', {
    VisibilityTimeout: 1200,
    RedrivePolicy: { deadLetterTargetArn: { 'Fn::GetAtt': [Match.stringLikeRegexp('^SupercutDeadLetterQueue'), 'Arn'] }, maxReceiveCount: 3 },
  });
  template.hasResourceProperties('AWS::CloudWatch::Alarm', {
    AlarmDescription: Match.stringLikeRegexp('supercut'),
    AlarmActions: [{ Ref: Match.stringLikeRegexp('^AlarmTopic') }],
  });
  template.hasResourceProperties('AWS::Lambda::Function', {
    Description: 'Secret Santa API (Go)',
    Environment: { Variables: Match.objectLike({ SUPERCUT_QUEUE_URL: { Ref: Match.stringLikeRegexp('^SupercutQueue') } }) },
  });
});

test('supercut Lambda reads finished videos and writes only parts and supercuts', () => {
  const policies = Object.entries(template.findResources('AWS::IAM::Policy')).filter(([id]) => id.startsWith('SupercutFunction'));
  expect(policies).toHaveLength(1);
  const statements = policies[0][1].Properties.PolicyDocument.Statement as { Action: string | string[]; Resource: unknown }[];
  const s3Resources = (prefixAction: string) =>
    JSON.stringify(statements.filter((s) => [s.Action].flat().some((a) => a.startsWith(prefixAction))).map((s) => s.Resource));
  expect(s3Resources('s3:GetObject')).toContain('/videos/*');
  expect(s3Resources('s3:GetObject')).toContain('/supercut-parts/*');
  expect(s3Resources('s3:GetObject')).not.toContain('/uploads/*');
  expect(s3Resources('s3:PutObject')).toContain('/supercut-parts/*');
  expect(s3Resources('s3:PutObject')).toContain('/supercuts/*');
  expect(s3Resources('s3:PutObject')).not.toContain('/videos/*');
  expect(s3Resources('s3:DeleteObject')).toContain('/supercut-parts/*');
  expect(s3Resources('s3:DeleteObject')).toContain('/supercuts/*');
  expect(s3Resources('s3:DeleteObject')).not.toContain('/videos/*');
});
