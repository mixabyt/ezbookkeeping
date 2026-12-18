<template>
    <f7-link :class="{ 'display-currency-switch': true, 'display-currency-switch-active': !isDefault }"
             :aria-label="tt('assets.displayCurrency')" @click="showSheet = true">
        <span>{{ currency }}</span>
    </f7-link>

    <f7-actions close-by-outside-click close-on-escape :opened="showSheet" @actions:closed="showSheet = false">
        <f7-actions-group>
            <f7-actions-label>{{ tt('assets.displayCurrency') }}</f7-actions-label>
            <f7-actions-button :key="code" :class="{ 'actions-button-selected': code === currency }"
                               @click="setCurrency(code)" v-for="code in availableCurrencies">
                <span>{{ code }}</span>
                <small class="margin-left-half">{{ getCurrencyName(code) }}</small>
                <small class="margin-left-half" v-if="code === defaultCurrency">({{ tt('assets.defaultCurrency') }})</small>
            </f7-actions-button>
        </f7-actions-group>
        <f7-actions-group>
            <f7-actions-button bold close>{{ tt('Cancel') }}</f7-actions-button>
        </f7-actions-group>
    </f7-actions>
</template>

<script setup lang="ts">
// fork: switch of the currency totals are shown in (display only)
import { ref, computed } from 'vue';

import { useI18n } from '@/locales/helpers.ts';
import { useDisplayCurrencyStore } from '@/stores/displayCurrency.ts';

const { tt, getCurrencyName } = useI18n();
const displayCurrencyStore = useDisplayCurrencyStore();

const showSheet = ref<boolean>(false);

const currency = computed<string>(() => displayCurrencyStore.currency);
const defaultCurrency = computed<string>(() => displayCurrencyStore.defaultCurrency);
const isDefault = computed<boolean>(() => displayCurrencyStore.isDefault);
const availableCurrencies = computed<string[]>(() => displayCurrencyStore.availableCurrencies);

function setCurrency(code: string): void {
    displayCurrencyStore.setCurrency(code);
    showSheet.value = false;
}
</script>

<style>
.display-currency-switch {
    font-size: var(--ebk-small-font-size, 14px);
    font-weight: 600;
}

.display-currency-switch-active {
    color: var(--f7-theme-color);
}
</style>
