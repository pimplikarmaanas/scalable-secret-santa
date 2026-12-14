import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as acm from 'aws-cdk-lib/aws-certificatemanager';
import * as apigwv2 from 'aws-cdk-lib/aws-apigatewayv2';
import { HttpLambdaIntegration } from 'aws-cdk-lib/aws-apigatewayv2-integrations';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import type { ApiDomain } from '../models/stack-props';

export interface HttpApiOptions {
  readonly handler: lambda.IFunction;
  readonly allowedOrigins: string[];
  readonly customDomain?: ApiDomain;
}

export interface HttpApiResources {
  readonly api: apigwv2.HttpApi;
  readonly stage: apigwv2.HttpStage;
  readonly domainName?: apigwv2.DomainName;
}

export function createHttpApi(scope: Construct, options: HttpApiOptions): HttpApiResources {
  const api = new apigwv2.HttpApi(scope, 'HttpApi', {
    description: 'Secret Santa API',
    corsPreflight: {
      allowOrigins: options.allowedOrigins,
      allowMethods: [
        apigwv2.CorsHttpMethod.GET,
        apigwv2.CorsHttpMethod.POST,
        apigwv2.CorsHttpMethod.PUT,
        apigwv2.CorsHttpMethod.PATCH,
        apigwv2.CorsHttpMethod.DELETE,
        apigwv2.CorsHttpMethod.OPTIONS,
      ],
      allowHeaders: ['Authorization', 'Content-Type'],
      maxAge: cdk.Duration.days(1),
    },
    createDefaultStage: false,
  });

  const integration = new HttpLambdaIntegration('ApiIntegration', options.handler, {
    scopePermissionToRoute: false,
  });
  // No ANY or OPTIONS route, so API Gateway answers CORS preflights itself.
  api.addRoutes({
    path: '/v1/{proxy+}',
    methods: [
      apigwv2.HttpMethod.GET,
      apigwv2.HttpMethod.POST,
      apigwv2.HttpMethod.PUT,
      apigwv2.HttpMethod.PATCH,
      apigwv2.HttpMethod.DELETE,
    ],
    integration,
  });

  const domainName = options.customDomain
    ? new apigwv2.DomainName(scope, 'ApiDomain', {
        domainName: options.customDomain.domainName,
        certificate: acm.Certificate.fromCertificateArn(scope, 'ApiCertificate', options.customDomain.certificateArn),
      })
    : undefined;

  const stage = api.addStage('DefaultStage', {
    autoDeploy: true,
    throttle: { rateLimit: 200, burstLimit: 400 },
    ...(domainName && { domainMapping: { domainName } }),
  });

  return { api, stage, domainName };
}
