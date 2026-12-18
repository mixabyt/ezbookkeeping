// fork: currency used to show totals, income and expense on the overview and account list.
// Display only: stored amounts never change. Kept per device (localStorage).
import { ref, computed } from 'vue';
import { defineStore } from 'pinia';

import { useUserStore } from './user.ts';
import { useExchangeRatesStore } from './exchangeRates.ts';

const displayCurrencyLocalStorageKey = 'ebk_app_display_currency';

// the only currencies offered besides the default currency of the user
const DISPLAY_CURRENCIES = ['UAH', 'USD', 'EUR'];

function loadSelected(): string {
    try {
        return localStorage.getItem(displayCurrencyLocalStorageKey) || '';
    } catch {
        return '';
    }
}

export const useDisplayCurrencyStore = defineStore('displayCurrency', () => {
    const userStore = useUserStore();
    const exchangeRatesStore = useExchangeRatesStore();

    const selected = ref<string>(loadSelected());

    const defaultCurrency = computed<string>(() => userStore.currentUserDefaultCurrency);

    function hasRate(currency: string): boolean {
        return currency === defaultCurrency.value || !!exchangeRatesStore.latestExchangeRateMap[currency];
    }

    // the selected currency while it can be converted to, otherwise the default currency
    const currency = computed<string>(() => {
        const value = selected.value;

        // a choice saved before the list was narrowed (e.g. BTC) falls back to the default currency
        if (!value || value === defaultCurrency.value || !DISPLAY_CURRENCIES.includes(value) || !hasRate(value) || !hasRate(defaultCurrency.value)) {
            return defaultCurrency.value;
        }

        return value;
    });

    const isDefault = computed<boolean>(() => currency.value === defaultCurrency.value);

    // default currency first, then UAH, USD, EUR; only those with a rate
    const availableCurrencies = computed<string[]>(() => {
        const result: string[] = [defaultCurrency.value];

        for (const code of DISPLAY_CURRENCIES) {
            if (code !== defaultCurrency.value && hasRate(code)) {
                result.push(code);
            }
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
