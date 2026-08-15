import { useSignal } from '@preact/signals';
import closeIconSvg from '@tabler/icons/outline/x.svg' with { type: 'text' };

import { Icon } from '@/components/icon';
import { useEditor } from '@/hooks';

interface DropTarget {
  id: string;
  position: 'before' | 'after';
}

const TAB_DRAG_TYPE = 'application/x-textend-tab';

export function TabBar() {
  const { activeTabId, closeTab, moveTab, switchTab, tabs } = useEditor();
  const dropTarget = useSignal<DropTarget | null>(null);

  return (
    <div
      class="tab-bar"
      onDragLeave={event => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
          dropTarget.value = null;
        }
      }}
    >
      {tabs.value.map(tab => {
        const dropPosition =
          dropTarget.value?.id === tab.id ? dropTarget.value.position : null;

        return (
          <div
            key={tab.id}
            class={`tab-bar__item${tab.id === activeTabId.value ? ' tab-bar__item--active' : ''}${dropPosition ? ` tab-bar__item--drop-${dropPosition}` : ''}`}
            draggable
            onDragEnd={() => {
              dropTarget.value = null;
            }}
            onDragOver={event => {
              const dataTransfer = event.dataTransfer!;

              if (!dataTransfer.types.includes(TAB_DRAG_TYPE)) {
                return;
              }
              event.preventDefault();
              dataTransfer.dropEffect = 'move';
              const bounds = event.currentTarget.getBoundingClientRect();
              const position =
                event.clientX < bounds.left + bounds.width / 2
                  ? 'before'
                  : 'after';
              const currentTarget = dropTarget.peek();

              if (
                currentTarget?.id !== tab.id ||
                currentTarget.position !== position
              ) {
                dropTarget.value = { id: tab.id, position };
              }
            }}
            onDragStart={event => {
              const dataTransfer = event.dataTransfer!;

              dataTransfer.effectAllowed = 'move';
              dataTransfer.setData(TAB_DRAG_TYPE, tab.id);
            }}
            onDrop={async event => {
              event.preventDefault();
              const id = event.dataTransfer!.getData(TAB_DRAG_TYPE);
              const target = dropTarget.peek();

              dropTarget.value = null;
              if (!id || target?.id !== tab.id) {
                return;
              }
              await moveTab(id, tab.id, target.position);
            }}
          >
            <button
              class="tab-bar__select"
              type="button"
              onClick={() => switchTab(tab.id)}
            >
              {tab.isModified && <span class="tab-bar__modified" />}
              <span
                class={`tab-bar__title${tab.isMissing ? ' tab-bar__title--missing' : ''}`}
              >
                {tab.name}
              </span>
            </button>
            <button
              aria-label={`Close ${tab.name}`}
              class="tab-bar__close"
              title="Close"
              type="button"
              onClick={() => closeTab(tab.id)}
            >
              <Icon svg={closeIconSvg} size={14} />
            </button>
          </div>
        );
      })}
    </div>
  );
}
