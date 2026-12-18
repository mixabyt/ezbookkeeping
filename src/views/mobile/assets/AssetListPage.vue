<template>
    <f7-page ptr @ptr:refresh="reload" @page:afterin="onPageAfterIn">
        <f7-navbar>
            <f7-nav-left :back-link="tt('Back')"></f7-nav-left>
            <f7-nav-title :title="tt('assets.listTitle')"></f7-nav-title>
            <f7-nav-right :class="{ 'navbar-compact-icons': true, 'disabled': loading }">
                <display-currency-switch />
                <f7-link icon-f7="plus" href="/assets/add" :aria-label="tt('Add')" v-if="enabled"></f7-link>
            </f7-nav-right>
        </f7-navbar>

        <f7-list strong inset dividers media-list class="margin-vertical" :class="{ 'skeleton-text': loading && !assets.length }">
            <f7-list-item :title="tt('assets.empty')" v-if="!loading && !assets.length"></f7-list-item>
            <f7-list-item link="#" :key="asset.symbol"
                          :title="asset.symbol" :subtitle="asset.name || typeName(asset.type)"
                          :after="formatUnitValue(asset)"
                          :text="asset.lastError ? asset.lastError : `${formatPriceUsd(asset)} · ${formatTime(asset.priceUpdatedTime)}`"
                          @click="f7router.navigate(`/assets/edit?symbol=${encodeURIComponent(asset.symbol)}`)"
                          v-for="asset in assets"></f7-list-item>
        </f7-list>
    </f7-page>
</template>

<script setup lang="ts">
// fork: list of assets, opened from the assets page
import DisplayCurrencySwitch from '@/components/mobile/DisplayCurrencySwitch.vue';

import type { Router } from 'framework7/types';

import { useI18n } from '@/locales/helpers.ts';
import { useI18nUIComponents } from '@/lib/ui/mobile.ts';
import { useAssetsPageBase } from '@/views/base/assets/AssetsPageBase.ts';

defineProps<{
    f7router: Router.Router;
}>();

const { tt } = useI18n();
const { showToast } = useI18nUIComponents();
const {
    loading,
    enabled,
    assets,
    typeName,
    formatTime,
    formatPriceUsd,
    formatUnitValue,
    load
} = useAssetsPageBase();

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

reload();
</script>
