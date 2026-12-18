import type { GlobalToken } from 'antd/es/theme/interface';
import type { SliderDataZoomComponentOption } from 'echarts';

export function timeSeriesSlider(
  token: GlobalToken,
): SliderDataZoomComponentOption {
  return {
    type: 'slider',
    xAxisIndex: 0,
    minValueSpan: 10_000,
    realtime: false,
    height: 22,
    bottom: 4,
    brushSelect: false,
    borderColor: token.colorBorder,
    backgroundColor: token.colorFillQuaternary,
    fillerColor: token.colorPrimaryBgHover,
    textStyle: { color: token.colorTextSecondary },
    labelFormatter: (value: number) => new Date(value).toLocaleTimeString(),
  };
}
