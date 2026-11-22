import { Construct } from 'constructs';
import * as ssm from 'aws-cdk-lib/aws-ssm';

// CloudFormation can't create SecureString parameters, so these are made by hand and only referenced here.
export function importSecureParameter(scope: Construct, id: string, parameterName: string): ssm.IStringParameter {
  return ssm.StringParameter.fromSecureStringParameterAttributes(scope, id, { parameterName });
}
