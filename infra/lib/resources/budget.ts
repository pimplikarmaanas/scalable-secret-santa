import { Construct } from 'constructs';
import * as budgets from 'aws-cdk-lib/aws-budgets';

/**
 * A monthly cost budget that emails `email` when actual spend passes 80% of
 * `monthlyUsd`, or the month's forecast passes 100%. It's the backstop for the
 * API and table caps: those are set for busy parties, not to keep the bill
 * small, so a runaway (a script, a page stuck refreshing) shows up here.
 * Budgets cover the whole AWS account, not just this stack.
 */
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
