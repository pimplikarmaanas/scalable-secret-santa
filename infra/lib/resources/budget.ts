import { Construct } from 'constructs';
import * as budgets from 'aws-cdk-lib/aws-budgets';

export function createCostBudget(scope: Construct, monthlyUsd: number, email: string): budgets.CfnBudget {
  const subscribers = [{ subscriptionType: 'EMAIL', address: email }];
  const alert = (notificationType: 'ACTUAL' | 'FORECASTED', threshold: number) => ({
    notification: { notificationType, comparisonOperator: 'GREATER_THAN', threshold, thresholdType: 'PERCENTAGE' },
    subscribers,
  });
  return new budgets.CfnBudget(scope, 'MonthlyCostBudget', {
    budget: {
      budgetName: 'Flockmas monthly cost',
      budgetType: 'COST',
      timeUnit: 'MONTHLY',
      budgetLimit: { amount: monthlyUsd, unit: 'USD' },
    },
    notificationsWithSubscribers: [alert('ACTUAL', 80), alert('FORECASTED', 100)],
  });
}
