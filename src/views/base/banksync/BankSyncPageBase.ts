// fork: shared logic of bank sync pages (desktop and mobile)
import { computed } from 'vue';
import type { Router } from 'framework7/types';

import { useI18n } from '@/locales/helpers.ts';

import { useSettingsStore } from '@/stores/setting.ts';
import { useUserStore } from '@/stores/user.ts';
import { useAccountsStore } from '@/stores/account.ts';
import { useTransactionCategoriesStore } from '@/stores/transactionCategory.ts';

import { CategoryType } from '@/core/category.ts';
import type { Account, CategorizedAccountWithDisplayBalance } from '@/models/account.ts';
import type { TransactionCategory } from '@/models/transaction_category.ts';
import type { BankSyncDirection, BankSyncMappingMode, BankSyncSuggestionSource, BankSyncPendingCountResponse } from '@/models/bank_sync.ts';

import { parseBigDecimal } from '@/lib/numeral.ts';
import { parseDateTimeFromUnixTime } from '@/lib/datetime.ts';

export function useBankSyncPageBase() {
    const {
        tt,
        formatAmountToLocalizedNumeralsWithCurrency,
        formatDateTimeToLongDateTime,
        getCategorizedAccountsWithDisplayBalance
    } = useI18n();

    const settingsStore = useSettingsStore();
    const userStore = useUserStore();
    const accountsStore = useAccountsStore();
    const transactionCategoriesStore = useTransactionCategoriesStore();

    const allCategories = computed<Record<number, TransactionCategory[]>>(() => transactionCategoriesStore.allTransactionCategories);
    const expenseCategories = computed<TransactionCategory[]>(() => allCategories.value[CategoryType.Expense] || []);
    const incomeCategories = computed<TransactionCategory[]>(() => allCategories.value[CategoryType.Income] || []);

    const allVisibleAccounts = computed<Account[]>(() => accountsStore.allVisiblePlainAccounts);
    const allVisibleCategorizedAccounts = computed<CategorizedAccountWithDisplayBalance[]>(() => getCategorizedAccountsWithDisplayBalance(
        allVisibleAccounts.value,
        settingsStore.appSettings.showAccountBalance,
        settingsStore.appSettings.accountCategoryOrders
    ));

    const mappingModes = computed<{ value: BankSyncMappingMode, name: string, description: string }[]>(() => [
        {
            value: 'mcc',
            name: tt('bankSync.mode.mcc'),
            description: tt('bankSync.mode.mccDescription')
        },
        {
            value: 'merchant',
            name: tt('bankSync.mode.merchant'),
            description: tt('bankSync.mode.merchantDescription')
        },
        {
            value: 'manual',
            name: tt('bankSync.mode.manual'),
            description: tt('bankSync.mode.manualDescription')
        }
    ]);

    function loadReferenceData(force: boolean): Promise<unknown> {
        return Promise.all([
            accountsStore.loadAllAccounts({ force }),
            transactionCategoriesStore.loadAllCategories({ force })
        ]);
    }

    function categoriesForDirection(direction: BankSyncDirection): TransactionCategory[] {
        return direction === 'income' ? incomeCategories.value : expenseCategories.value;
    }

    // "Food / Groceries", empty for "0" or unknown
    function categoryDisplayName(categoryId: string | null | undefined): string {
        if (!categoryId || categoryId === '0') {
            return '';
        }

        const category = transactionCategoriesStore.allTransactionCategoriesMap[categoryId];

        if (!category) {
            return tt('Unknown');
        }

        const parent = category.parentId && category.parentId !== '0' ? transactionCategoriesStore.allTransactionCategoriesMap[category.parentId] : undefined;

        return parent ? `${parent.name} / ${category.name}` : category.name;
    }

    function accountDisplayName(accountId: string | null | undefined): string {
        if (!accountId || accountId === '0') {
            return '';
        }

        const account = accountsStore.allAccountsMap[accountId];

        if (!account) {
            return tt('Unknown');
        }

        const parent = account.parentId && account.parentId !== '0' ? accountsStore.allAccountsMap[account.parentId] : undefined;

        return parent ? `${parent.name} / ${account.name}` : account.name;
    }

    // signed amount in the currency of the mapped account (default currency when not mapped yet)
    function formatAmount(amount: number, accountId?: string): string {
        const account = accountId && accountId !== '0' ? accountsStore.allAccountsMap[accountId] : undefined;
        const currency = account && account.currency ? account.currency : userStore.currentUserDefaultCurrency;
        const formatted = formatAmountToLocalizedNumeralsWithCurrency(parseBigDecimal(Math.abs(amount)), currency);

        return amount < 0 ? `−${formatted}` : `+${formatted}`;
    }

    function formatTime(unixTime: number): string {
        return formatDateTimeToLongDateTime(parseDateTimeFromUnixTime(unixTime));
    }

    function directionName(direction: BankSyncDirection): string {
        return direction === 'income' ? tt('Income') : tt('Expense');
    }

    function mccRangeText(mccFrom: number, mccTo: number): string {
        return mccFrom === mccTo ? `MCC ${mccFrom}` : `MCC ${mccFrom}–${mccTo}`;
    }

    function suggestionSourceName(source: BankSyncSuggestionSource | undefined): string {
        switch (source) {
            case 'merchant_rule':
                return tt('bankSync.suggestion.merchantRule');
            case 'mcc_rule':
                return tt('bankSync.suggestion.mccRule');
            case 'history':
                return tt('bankSync.suggestion.history');
            default:
                return '';
        }
    }

    // texts of the home page block: the main line is about confirmation, the rest is short
    function pendingSummary(count: BankSyncPendingCountResponse): { main: string, details: string } {
        const parts: string[] = [];

        if (count.needsReview > 0) {
            parts.push(tt('bankSync.overview.needsReview', { count: count.needsReview }));
        }

        if (count.waitingMapping > 0) {
            parts.push(tt('bankSync.overview.waitingMapping', { count: count.waitingMapping }));
        }

        if (count.failed > 0) {
            parts.push(tt('bankSync.overview.failed', { count: count.failed }));
        }

        const main = parts[0] || '';

        return { main: main.charAt(0).toUpperCase() + main.slice(1), details: parts.slice(1).join(' · ') };
    }

    function shortBankAccountId(bankAccountId: string): string {
        return bankAccountId.length > 10 ? `…${bankAccountId.slice(-6)}` : bankAccountId;
    }

    return {
        // computed states
        allCategories,
        expenseCategories,
        incomeCategories,
        allVisibleAccounts,
        allVisibleCategorizedAccounts,
        mappingModes,
        // functions
        loadReferenceData,
        categoriesForDirection,
        categoryDisplayName,
        accountDisplayName,
        formatAmount,
        formatTime,
        directionName,
        mccRangeText,
        suggestionSourceName,
        shortBankAccountId,
        pendingSummary
    };
}

// Back to the parent page of a mobile bank sync page. A page opened directly (reload, app resume,
// restored url) has no real previous page in the router history, so a plain back does nothing:
// then the parent page is opened instead.
export function goBackToBankSyncParent(router: Router.Router, parentUrl: string): void {
    const history = router.history;
    const previousUrl = history.length >= 2 ? history[history.length - 2] : '';

    if (previousUrl === parentUrl) {
        router.back();
    } else {
        router.navigate(parentUrl, { reloadAll: true });
    }
}
