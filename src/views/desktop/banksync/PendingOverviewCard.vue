<template>
    <v-card class="overview-widget bank-sync-pending-card cursor-pointer" @click="open" v-if="visible">
        <template #title>
            <overview-widget-header :title="tt('bankSync.overview.title')" :icon="mdiBankTransfer" />
        </template>

        <v-card-text class="overview-widget__body d-flex align-center mt-2">
            <v-avatar rounded="lg" variant="tonal" color="primary" size="40">
                <span class="text-title-medium font-weight-bold">{{ bankSyncStore.totalPendingCount }}</span>
            </v-avatar>
            <div class="d-flex flex-column ms-4 text-truncate">
                <span class="text-title-medium text-truncate">{{ summary.main }}</span>
                <span class="text-body-medium text-medium-emphasis text-truncate" v-if="summary.details">{{ summary.details }}</span>
            </div>
            <v-spacer />
            <v-btn color="primary" variant="tonal" :append-icon="mdiChevronRight" @click.stop="open">{{ tt('bankSync.overview.view') }}</v-btn>
        </v-card-text>
    </v-card>
</template>

<script setup lang="ts">
// fork: bank sync, home page block shown only while bank transactions wait for the user
import OverviewWidgetHeader from '@/views/desktop/overview/widgets/OverviewWidgetHeader.vue';

import { computed } from 'vue';
import { useRouter } from 'vue-router';

import { useI18n } from '@/locales/helpers.ts';
import { useBankSyncPageBase } from '@/views/base/banksync/BankSyncPageBase.ts';
import { useBankSyncStore } from '@/stores/bankSync.ts';

import { mdiBankTransfer, mdiChevronRight } from '@mdi/js';

const router = useRouter();
const { tt } = useI18n();
const { pendingSummary } = useBankSyncPageBase();
const bankSyncStore = useBankSyncStore();

const visible = computed<boolean>(() => bankSyncStore.enabled && bankSyncStore.totalPendingCount > 0);
const summary = computed(() => pendingSummary(bankSyncStore.pendingCount));

function open(): void {
    router.push('/bank_sync');
}
</script>
