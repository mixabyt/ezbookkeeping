<template>
    <v-btn :color="isDefault ? 'default' : 'primary'" :variant="isDefault ? 'outlined' : 'tonal'"
           :density="density" :prepend-icon="mdiSwapHorizontal">
        {{ currency }}
        <v-tooltip activator="parent">{{ tt('assets.displayCurrency') }}</v-tooltip>
        <v-menu activator="parent" max-height="420">
            <v-list density="compact">
                <v-list-subheader>{{ tt('assets.displayCurrency') }}</v-list-subheader>
                <v-list-item :key="code" :value="code" :active="code === currency"
                             :title="code" :subtitle="getCurrencyName(code)"
                             @click="setCurrency(code)"
                             v-for="code in availableCurrencies">
                    <template #append>
                        <small class="text-medium-emphasis" v-if="code === defaultCurrency">{{ tt('assets.defaultCurrency') }}</small>
                    </template>
                </v-list-item>
            </v-list>
        </v-menu>
    </v-btn>
</template>

<script setup lang="ts">
// fork: switch of the currency totals are shown in (display only)
import { computed } from 'vue';

import { useI18n } from '@/locales/helpers.ts';
import { useDisplayCurrencyStore } from '@/stores/displayCurrency.ts';

import type { ComponentDensity } from '@/lib/ui/desktop.ts';

import { mdiSwapHorizontal } from '@mdi/js';

defineProps<{
    density?: ComponentDensity;
}>();

const { tt, getCurrencyName } = useI18n();
const displayCurrencyStore = useDisplayCurrencyStore();

const currency = computed<string>(() => displayCurrencyStore.currency);
const defaultCurrency = computed<string>(() => displayCurrencyStore.defaultCurrency);
const isDefault = computed<boolean>(() => displayCurrencyStore.isDefault);
const availableCurrencies = computed<string[]>(() => displayCurrencyStore.availableCurrencies);

function setCurrency(code: string): void {
    displayCurrencyStore.setCurrency(code);
}
</script>
