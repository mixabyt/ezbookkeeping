<template>
    <f7-page ptr @ptr:refresh="reload" @page:afterin="onPageAfterIn">
        <f7-navbar>
            <f7-nav-left :back-link="tt('Back')"></f7-nav-left>
            <f7-nav-title :title="tt('assets.title')"></f7-nav-title>
            <f7-nav-right :class="{ 'navbar-compact-icons': true, 'disabled': loading }">
                <display-currency-switch />
                <f7-link icon-f7="plus" href="/assets/add" :aria-label="tt('Add')" v-if="enabled"></f7-link>
            </f7-nav-right>
        </f7-navbar>

        <f7-list strong inset class="margin-vertical" v-if="!enabled">
            <f7-list-item :title="tt('assets.notEnabled')"></f7-list-item>
        </f7-list>

        <template v-else>
            <f7-block class="margin-vertical-half" v-if="settings && !settings.stockPricesConfigured">
                <small>{{ tt('assets.stockPricesNotConfigured') }}</small>
            </f7-block>

            <f7-list strong inset dividers media-list class="margin-vertical" :class="{ 'skeleton-text': loading && !assets.length }">
                <f7-list-item :title="tt('assets.empty')" v-if="!loading && !assets.length"></f7-list-item>
                <f7-list-item link="#" :key="asset.symbol"
                              :title="asset.symbol" :subtitle="asset.name || typeName(asset.type)"
                              :after="formatUnitValue(asset)"
                              :text="asset.lastError ? asset.lastError : `${formatPriceUsd(asset)} · ${formatTime(asset.priceUpdatedTime)}`"
                              @click="f7router.navigate(`/assets/edit?symbol=${encodeURIComponent(asset.symbol)}`)"
                              v-for="asset in assets"></f7-list-item>
            </f7-list>

            <f7-list strong inset dividers class="margin-vertical">
                <f7-list-item link="#" :title="tt('assets.refreshInterval')"
                              :after="settings ? formatInterval(settings.refreshIntervalMinutes) : ''"
                              :class="{ 'disabled': submitting || !settings }"
                              @click="showIntervalSheet = true"></f7-list-item>
                <f7-list-item :title="tt('assets.lastRefresh')" :after="settings ? formatTime(settings.lastRefreshTime) : ''"></f7-list-item>
                <f7-list-button :class="{ 'disabled': submitting || refreshing || !assets.length }" @click="refreshPrices">{{ tt('assets.refreshNow') }}</f7-list-button>
            </f7-list>

            <f7-block-title>{{ tt('assets.howTo.title') }}</f7-block-title>
            <f7-block strong inset class="margin-vertical-half">
                <ol class="no-margin no-padding-left padding-left">
                    <li>{{ tt('assets.howTo.step1') }}</li>
                    <li>{{ tt('assets.howTo.step2') }}</li>
                    <li>{{ tt('assets.howTo.step3') }}</li>
                    <li>{{ tt('assets.howTo.step4') }}</li>
                </ol>
            </f7-block>
        </template>

        <f7-actions close-by-outside-click close-on-escape :opened="showIntervalSheet" @actions:closed="showIntervalSheet = false">
            <f7-actions-group>
                <f7-actions-label>{{ tt('assets.refreshInterval') }}</f7-actions-label>
                <f7-actions-button :key="interval.value" @click="saveInterval(interval.value)" v-for="interval in refreshIntervals">
                    {{ interval.name }}
                </f7-actions-button>
            </f7-actions-group>
            <f7-actions-group>
                <f7-actions-button bold close>{{ tt('Cancel') }}</f7-actions-button>
            </f7-actions-group>
        </f7-actions>
    </f7-page>
</template>

<script setup lang="ts">
// fork: assets (crypto, stocks) usable as account currencies
import DisplayCurrencySwitch from '@/components/mobile/DisplayCurrencySwitch.vue';

import { ref } from 'vue';
import type { Router } from 'framework7/types';

import { useI18n } from '@/locales/helpers.ts';
import { useI18nUIComponents, showLoading, hideLoading } from '@/lib/ui/mobile.ts';
import { useAssetsPageBase } from '@/views/base/assets/AssetsPageBase.ts';
import { useAssetsStore } from '@/stores/assets.ts';

defineProps<{
    f7router: Router.Router;
}>();

const { tt } = useI18n();
const { showToast } = useI18nUIComponents();
const {
    loading,
    submitting,
    enabled,
    assets,
    settings,
    refreshIntervals,
    formatInterval,
    typeName,
    formatTime,
    formatPriceUsd,
    formatUnitValue,
    load
} = useAssetsPageBase();

const assetsStore = useAssetsStore();

const refreshing = ref<boolean>(false);
const showIntervalSheet = ref<boolean>(false);

function handleError(error: { processed?: boolean, message?: string }): void {
    if (!error.processed) {
        showToast(error.message || String(error));
    }
}

function reload(done?: () => void): void {
    load().then(() => {
        done?.();
    }).catch(error => {
        done?.();
        handleError(error);
    });
}

function onPageAfterIn(): void {
    if (!loading.value) {
        reload();
    }
}

function refreshPrices(): void {
    refreshing.value = true;
    showLoading();

    assetsStore.refreshPrices().then(() => {
        refreshing.value = false;
        hideLoading();
        showToast('assets.pricesRefreshed');
    }).catch(error => {
        refreshing.value = false;
        hideLoading();
        handleError(error);
    });
}

function saveInterval(minutes: number): void {
    showIntervalSheet.value = false;

    if (settings.value && settings.value.refreshIntervalMinutes === minutes) {
        return;
    }

    submitting.value = true;

    assetsStore.updateRefreshInterval(minutes).then(() => {
        submitting.value = false;
        showToast('assets.saved');
    }).catch(error => {
        submitting.value = false;
        handleError(error);
    });
}

reload();
</script>
