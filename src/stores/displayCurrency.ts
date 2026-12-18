// fork: currency used to show totals, income and expense on the overview and account list.
// Display only: stored amounts never change. Kept per device (localStorage).
import { ref, computed } from 'vue';
import { defineStore } from 'pinia';

import { useUserStore } from './user.ts';
import { useAccountsStore } from './account.ts';
import { useExchangeRatesStore } from './exchangeRates.ts';

import { AccountType } from '@/core/account.ts';
import { ACCOUNT_CURRENCY_NOT_SET_VALUE } from '@/consts/currency.ts';
import { getAllAssetCurrencies } from '@/lib/assets.ts';

const displayCurrencyLocalStorageKey = 'ebk_app_display_currency';

// offered even without an account in them
const COMMON_DISPLAY_CURRENCIES = ['UAH', 'USD', 'EUR'];

function loadSelected(): string {
    try {
        return localStorage.getItem(displayCurrencyLocalStorageKey) || '';
    } catch {
        return '';
    }
}

export const useDisplayCurrencyStore = defineStore('displayCurrency', () => {
    const userStore = useUserStore();
    const accountsStore = useAccountsStore();
    const exchangeRatesStore = useExchangeRatesStore();

    const selected = ref<string>(loadSelected());

    const defaultCurrency = computed<string>(() => userStore.currentUserDefaultCurrency);

    function hasRate(currency: string): boolean {
        return currency === defaultCurrency.value || !!exchangeRatesStore.latestExchangeRateMap[currency];
    }

    // the selected currency while it can be converted to, otherwise the default currency
    const currency = computed<string>(() => {
        const value = selected.value;

        if (!value || value === defaultCurrency.value || !hasRate(value) || !hasRate(defaultCurrency.value)) {
            return defaultCurrency.value;
        }

        return value;
    });

    const isDefault = computed<boolean>(() => currency.value === defaultCurrency.value);

    // default currency, currencies of accounts, common ones and assets; only those with a rate
    const availableCurrencies = computed<string[]>(() => {
        const result: string[] = [defaultCurrency.value];
        const seen: Record<string, boolean> = { [defaultCurrency.value]: true };

        const add = (code: string | undefined): void => {
            if (code && code !== ACCOUNT_CURRENCY_NOT_SET_VALUE && !seen[code] && hasRate(code)) {
                seen[code] = true;
                result.push(code);
            }
        };

        for (const account of accountsStore.allAccounts) {
            if (account.type === AccountType.MultiSubAccounts.type && account.subAccounts) {
                for (const subAccount of account.subAccounts) {
                    add(subAccount.currency);
                }
            } else {
                add(account.currency);
            }
        }

        for (const code of COMMON_DISPLAY_CURRENCIES) {
            add(code);
        }

        for (const asset of getAllAssetCurrencies()) {
            add(asset.symbol);
        }

        return result;
    });

    function setCurrency(code: string): void {
        selected.value = code === defaultCurrency.value ? '' : code;

        try {
            if (selected.value) {
                localStorage.setItem(displayCurrencyLocalStorageKey, selected.value);
            } else {
                localStorage.removeItem(displayCurrencyLocalStorageKey);
            }
        } catch {
            // storage disabled: the choice lasts for this session
        }
    }

    return {
        // computed states
        currency,
        defaultCurrency,
        isDefault,
        availableCurrencies,
        // functions
        setCurrency
    };
});
