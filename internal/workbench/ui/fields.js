export const fields = [{
  key: 'pattern',
  label: '滤色阵列',
  options: [['RGGB', 'RGGB'], ['BGGR', 'BGGR'], ['GRBG', 'GRBG'], ['GBRG', 'GBRG']]
}, {
  key: 'method',
  label: '重建方式',
  options: [['bilinear', '双线性'], ['nearest', '最近通道']]
}, {
  key: 'black',
  label: '黑点',
  min: 0,
  max: 0.4,
  step: 0.005
}, {
  key: 'white',
  label: '白点',
  min: 0.5,
  max: 1,
  step: 0.005
}, {
  key: 'red',
  label: '红通道增益',
  min: 0.25,
  max: 4,
  step: 0.01
}, {
  key: 'blue',
  label: '蓝通道增益',
  min: 0.25,
  max: 4,
  step: 0.01
}, {
  key: 'ev',
  label: '曝光挡数',
  min: -4,
  max: 4,
  step: 0.1
}];
